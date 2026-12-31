// Package host runs agents inside a private tmux server, so they keep working
// when Agentaut closes and are still there when it opens again.
package host

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// config is all the private server reads. The user's own tmux.conf is not used.
const config = `# Written by Agentaut. Changes here are overwritten.
set -s default-terminal tmux-256color
set -s escape-time 0
set -s set-clipboard on
set -sq extended-keys always
set -sq extended-keys-format csi-u
set -asq terminal-features 'xterm*:RGB:extkeys:sync:hyperlinks:clipboard:usstyle'
set -g status off
set -g prefix None
set -g prefix2 None
set -g mouse on
set -g focus-events on
set -g history-limit 20000
set -g set-titles off
set -g window-size latest
set -g detach-on-destroy on
set -gq remain-on-exit failed
set -gq remain-on-exit-format ''
set -gq allow-passthrough off
set -ga update-environment ' WAYLAND_DISPLAY HYPRLAND_INSTANCE_SIGNATURE XDG_RUNTIME_DIR DBUS_SESSION_BUS_ADDRESS'
unbind -qn MouseDown3Pane
unbind -qn M-MouseDown3Pane
`

// ErrNoTmux means tmux is not installed.
var ErrNoTmux = errors.New("tmux is needed to run agents here, install it first")

// Server is the private tmux server.
type Server struct {
	socket, conf string

	mu      sync.Mutex
	touched map[string]time.Time // when Agentaut last made a session draw
	seen    map[string]seen
}

func (s *Server) touch(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.touched[name] = time.Now()
}

// New prepares the server. It starts by itself with the first session.
func New() (*Server, error) {
	if _, err := exec.LookPath("tmux"); err != nil {
		return nil, ErrNoTmux
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return nil, err
	}
	s := &Server{touched: map[string]time.Time{}, seen: map[string]seen{}, socket: os.Getenv("AGENTAUT_TMUX"), conf: filepath.Join(cache, "agentaut", "tmux.conf")}
	if s.socket == "" {
		s.socket = "agentaut"
	}
	if err := os.MkdirAll(filepath.Dir(s.conf), 0o700); err != nil {
		return nil, err
	}
	return s, os.WriteFile(s.conf, []byte(config), 0o600)
}

func (s *Server) command(ctx context.Context, args ...string) *exec.Cmd {
	// -u: without it tmux replaces every non-ASCII character by "_".
	cmd := exec.CommandContext(ctx, "tmux", append([]string{"-u", "-L", s.socket, "-f", s.conf}, args...)...)
	cmd.Env = cleanEnv(os.Environ())
	return cmd
}

func (s *Server) run(ctx context.Context, args ...string) (string, error) {
	out, err := s.command(ctx, args...).Output()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		if text := strings.TrimSpace(string(exit.Stderr)); text != "" {
			return "", errors.New("tmux: " + text)
		}
	}
	return string(out), err
}

// cleanEnv drops what must not reach the agents: the tmux this program runs in
// and, when an agent started this program, the marks of that agent's session.
func cleanEnv(env []string) []string {
	nested := slices.ContainsFunc(env, func(v string) bool { return strings.HasPrefix(v, "CLAUDECODE=") })
	return slices.DeleteFunc(slices.Clone(env), func(v string) bool {
		return strings.HasPrefix(v, "TMUX=") || strings.HasPrefix(v, "TMUX_PANE=") || nested && strings.HasPrefix(v, "CLAUDE")
	})
}

// Spec describes a session to start.
type Spec struct {
	Tool string
	ID   string // the tool's own session id, when it is known
	Dir  string
	Args []string // program and arguments, run without a shell
}

// Start runs a program in a new session and returns the name of the session.
func (s *Server) Start(ctx context.Context, spec Spec, w, h int) (string, error) {
	if info, err := os.Stat(spec.Dir); err != nil {
		return "", err
	} else if !info.IsDir() {
		return "", fmt.Errorf("%s is not a folder", spec.Dir)
	}
	name := spec.Tool + "-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	args := []string{"new-session", "-d", "-s", name, "-x", strconv.Itoa(max(w, 20)), "-y", strconv.Itoa(max(h, 5)),
		"-c", word(spec.Dir), "-e", word("PATH=" + os.Getenv("PATH")), "-e", "COLORTERM=truecolor", "--"}
	if len(spec.Args) == 1 {
		args = append(args, "env") // tmux gives a single word to a shell
	}
	for _, a := range spec.Args {
		args = append(args, word(a))
	}
	for option, value := range map[string]string{"@tool": spec.Tool, "@id": spec.ID, "@dir": spec.Dir} {
		args = append(args, ";", "set-option", "-t", "="+name+":", option, word(value))
	}
	_, err := s.run(ctx, args...)
	return name, err
}

// word keeps tmux from reading a trailing semicolon as the end of a command.
func word(s string) string {
	if strings.HasSuffix(s, ";") {
		return s[:len(s)-1] + `\;`
	}
	return s
}

// Pane is one hosted session.
type Pane struct {
	Name    string
	PID     int
	Dead    bool // the program failed; its last screen is kept
	Started time.Time
	Changed time.Time // last output
	Tool    string
	ID      string
	Dir     string
	Title   string // set by the program
}

const separator = "<|>"

var fields = strings.Join([]string{"#{session_name}", "#{pane_pid}", "#{pane_dead}", "#{session_created}", "#{window_activity}",
	"#{@tool}", "#{@id}", "#{@dir}", "#{pane_title}"}, separator) // the title is last: the program controls it

// List returns the hosted sessions, oldest first.
func (s *Server) List(ctx context.Context) ([]Pane, error) {
	out, err := s.run(ctx, "list-panes", "-a", "-F", fields)
	if err != nil {
		if strings.Contains(err.Error(), "no server running") || strings.Contains(err.Error(), "error connecting") {
			return nil, nil
		}
		return nil, err
	}
	return parse(out), nil
}

func parse(out string) (list []Pane) {
	for line := range strings.Lines(out) {
		f := strings.SplitN(strings.TrimSuffix(line, "\n"), separator, 9)
		if len(f) < 9 {
			continue
		}
		pid, _ := strconv.Atoi(f[1])
		list = append(list, Pane{Name: f[0], PID: pid, Dead: f[2] == "1", Started: unix(f[3]), Changed: unix(f[4]),
			Tool: f[5], ID: f[6], Dir: f[7], Title: f[8]})
	}
	return list
}

func unix(s string) time.Time {
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return time.Time{}
	}
	return time.Unix(n, 0)
}

// Stop ends a session and the program in it.
func (s *Server) Stop(ctx context.Context, name string) error {
	_, err := s.run(ctx, "kill-session", "-t", "="+name)
	return err
}

// leaveScroll returns a scrolled-back session to its live screen.
func (s *Server) leaveScroll(name string) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = s.command(ctx, "send-keys", "-t", "="+name+":", "-X", "cancel").Run() // fails when it is not scrolled
}
