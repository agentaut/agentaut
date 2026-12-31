// Package window brings the terminal window that runs a session to the front.
package window

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/agentaut/agentaut/internal/codex"
	"github.com/agentaut/agentaut/internal/session"
)

// ErrNotFound means no open terminal window runs the session.
var ErrNotFound = errors.New("no open window runs this session")

// Focus shows the window, and the tmux pane if there is one, of a session.
func Focus(ctx context.Context, s session.Session) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	pids := []int{s.PID}
	sure := false // Codex does not say which process shows a session
	if s.Tool == session.Codex {
		open := codex.OpenWindows()
		if pids = open[s.Dir]; len(pids) == 0 { // started with another folder
			for _, p := range open {
				pids = append(pids, p...)
			}
		} else {
			sure = len(pids) == 1
		}
	}
	var found []target
	for _, pid := range pids {
		if pid <= 0 {
			continue
		}
		t, err := locate(ctx, pid)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		found = append(found, t...)
	}
	if len(found) == 0 {
		return ErrNotFound
	}
	t, ok := best(found, s.Title)
	if !ok && s.Tool == session.Codex && (!sure || strings.Contains(found[0].title, " | ")) {
		return ErrNotFound // these windows show other sessions
	}
	return t.focus(ctx)
}

// target is one place a session may be shown.
type target struct {
	address string // Hyprland window
	title   string
	socket  string // tmux server, when the session runs in tmux
	pane    string
}

// best picks the target whose title names the session, or the first one and
// false. Claude Code and Codex both put the session title in the window title,
// with status marks in front and an ellipsis when it is long.
func best(list []target, title string) (target, bool) {
	mark := func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }
	title = strings.TrimFunc(title, mark)
	var short *target
	for i, t := range list {
		for part := range strings.SplitSeq(t.title, " | ") {
			part = strings.TrimSpace(part)
			cut := strings.HasSuffix(part, "…") || strings.HasSuffix(part, "...")
			part = strings.TrimFunc(part, mark)
			if part != "" && part == title {
				return t, true
			}
			if cut && part != "" && strings.HasPrefix(title, part) && short == nil {
				short = &list[i]
			}
		}
	}
	if short != nil {
		return *short, true
	}
	return list[0], false
}

func locate(ctx context.Context, pid int) ([]target, error) {
	env := environ(pid)
	socket, _, _ := strings.Cut(env["TMUX"], ",")
	pane := env["TMUX_PANE"]
	if socket == "" || pane == "" {
		return windows(ctx, pid)
	}
	out, err := tmux(ctx, socket, "display-message", "-p", "-t", pane, "#{session_name}\t#{pane_title}")
	if err != nil {
		return nil, ErrNotFound // the pane is gone
	}
	name, title, _ := strings.Cut(strings.TrimSpace(out), "\t")
	out, err = tmux(ctx, socket, "list-clients", "-t", "="+name, "-F", "#{client_pid}")
	if err != nil {
		return nil, err
	}
	clients := strings.Fields(out)
	if len(clients) == 0 {
		return nil, fmt.Errorf("tmux session %q is not open in any window; run: tmux attach -t %s", name, name)
	}
	client, err := strconv.Atoi(clients[0])
	if err != nil {
		return nil, err
	}
	found, err := windows(ctx, client)
	for i := range found {
		found[i].socket, found[i].pane, found[i].title = socket, pane, title
	}
	return found, err
}

func (t target) focus(ctx context.Context) error {
	if t.pane != "" {
		if _, err := tmux(ctx, t.socket, "select-window", "-t", t.pane, ";", "select-pane", "-t", t.pane); err != nil {
			return err
		}
	}
	// Hyprland with a Lua config takes the first form, older ones the second.
	var out []byte
	for _, args := range [][]string{
		{"dispatch", fmt.Sprintf("hl.dsp.focus({window='address:%s'})", t.address)},
		{"dispatch", "focuswindow", "address:" + t.address},
	} {
		out, _ = exec.CommandContext(ctx, "hyprctl", args...).CombinedOutput() // failures are reported in the output
		if strings.TrimSpace(string(out)) == "ok" {
			return nil
		}
	}
	return fmt.Errorf("Hyprland could not focus the window: %s", session.Line(string(out)))
}

// windows returns the windows of the closest ancestor of pid that has any.
func windows(ctx context.Context, pid int) ([]target, error) {
	if os.Getenv("HYPRLAND_INSTANCE_SIGNATURE") == "" {
		return nil, errors.New("jumping to a window needs Hyprland for now")
	}
	out, err := exec.CommandContext(ctx, "hyprctl", "clients", "-j").Output()
	if err != nil {
		return nil, fmt.Errorf("hyprctl clients: %w", err)
	}
	var clients []struct {
		Address string `json:"address"`
		PID     int    `json:"pid"`
		Title   string `json:"title"`
	}
	if err := json.Unmarshal(out, &clients); err != nil {
		return nil, fmt.Errorf("hyprctl clients: %w", err)
	}
	for ; pid > 1; pid = parent(pid) {
		var found []target
		for _, c := range clients {
			if c.PID == pid {
				found = append(found, target{address: c.Address, title: c.Title})
			}
		}
		if len(found) > 0 {
			return found, nil
		}
	}
	return nil, ErrNotFound
}

func tmux(ctx context.Context, socket string, args ...string) (string, error) {
	out, err := exec.CommandContext(ctx, "tmux", append([]string{"-S", socket}, args...)...).Output()
	return string(out), err
}

// parent returns 0 when the process is gone, which ends the walk.
func parent(pid int) int {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return 0
	}
	// The name in brackets can hold spaces, so count from the last bracket.
	fields := bytes.Fields(b[bytes.LastIndexByte(b, ')')+1:])
	if len(fields) < 2 {
		return 0
	}
	ppid, _ := strconv.Atoi(string(fields[1]))
	return ppid
}

func environ(pid int) map[string]string {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/environ", pid))
	if err != nil {
		return nil
	}
	env := map[string]string{}
	for kv := range strings.SplitSeq(string(b), "\x00") {
		if k, v, ok := strings.Cut(kv, "="); ok && (k == "TMUX" || k == "TMUX_PANE") {
			env[k] = v
		}
	}
	return env
}
