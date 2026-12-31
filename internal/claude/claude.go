// Package claude reads Claude Code sessions.
package claude

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/agentaut/agentaut/internal/session"
)

// keepEnded is how long a background session stays listed after it ends.
const keepEnded = 24 * time.Hour

type cached struct {
	size int64
	mod  time.Time
	t    transcript
}

// The list of sessions is read again after listEvery, or after changedEvery
// when something seems to have changed. Busy sessions change all the time.
const (
	listEvery    = 5 * time.Second
	changedEvery = 1900 * time.Millisecond // just under two refreshes
)

// Source lists Claude Code sessions. It is not safe for concurrent use.
type Source struct {
	agents []agent
	listed time.Time
	print  string // what the state files looked like at that time

	paths map[string]string
	cache map[string]cached
}

// New returns a ready Source.
func New() *Source { return &Source{paths: map[string]string{}, cache: map[string]cached{}} }

// agent is one entry of `claude agents --json`.
type agent struct {
	ID         string `json:"id"`
	SessionID  string `json:"sessionId"`
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	Cwd        string `json:"cwd"`
	PID        int    `json:"pid"`
	StartedAt  int64  `json:"startedAt"`
	Status     string `json:"status"` // interactive: idle, busy, waiting
	State      string `json:"state"`  // background: working, blocked, done, failed, stopped
	WaitingFor string `json:"waitingFor"`
}

// List returns the current sessions. A computer without Claude Code has none.
func (s *Source) List(ctx context.Context) ([]session.Session, error) {
	agents, err := s.running(ctx)
	if err != nil {
		return nil, err
	}
	var list []session.Session
	for _, a := range agents {
		sess := build(a, s.transcript(a.SessionID))
		ended := a.Kind == "background" && a.PID == 0 && sess.State != session.NeedsYou && sess.State != session.Working
		if ended && time.Since(sess.Since) > keepEnded {
			continue
		}
		list = append(list, sess)
	}
	return list, nil
}

// running asks Claude Code for its sessions. Starting that program every second
// is costly, so the last answer is reused while its state files are unchanged.
func (s *Source) running(ctx context.Context) ([]agent, error) {
	print := fingerprint()
	if age := time.Since(s.listed); age < changedEvery || print == s.print && age < listEvery {
		return s.agents, nil
	}
	agents, err := ask(ctx)
	if err != nil {
		return nil, err
	}
	s.agents, s.listed, s.print = agents, time.Now(), print
	return agents, nil
}

func ask(ctx context.Context) ([]agent, error) {
	out, err := exec.CommandContext(ctx, "claude", "agents", "--json", "--all").Output()
	if errors.Is(err, exec.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("claude agents: %w", err)
	}
	var agents []agent
	if err := json.Unmarshal(out, &agents); err != nil {
		return nil, fmt.Errorf("claude agents gave unexpected output: %w", err)
	}
	return agents, nil
}

// fingerprint changes when Claude Code writes the state of any session. Only
// the times are used, because the content of these files is not documented.
func fingerprint() string {
	var b strings.Builder
	for _, pattern := range []string{"sessions/*.json", "jobs/*/state.json"} {
		files, _ := filepath.Glob(filepath.Join(configDir(), pattern)) // only fails on a bad pattern
		for _, f := range files {
			if info, err := os.Stat(f); err == nil {
				fmt.Fprintln(&b, f, info.ModTime().UnixNano())
			}
		}
	}
	return b.String()
}

func configDir() string {
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".claude")
}

func build(a agent, t transcript) session.Session {
	s := session.Session{
		ID:          a.SessionID,
		Tool:        session.Claude,
		Title:       session.Line(cmp.Or(t.Title, t.LastPrompt, a.Name, filepath.Base(a.Cwd))),
		Dir:         session.Line(a.Cwd),
		LastPrompt:  session.Clean(t.LastPrompt),
		LastMessage: session.Clean(t.LastMessage),
		Started:     time.UnixMilli(a.StartedAt),
		PID:         a.PID,
	}
	if a.Kind == "background" {
		s.JobID = a.ID
	}
	s.Since = t.UpdatedAt
	switch cmp.Or(a.Status, a.State) {
	case "waiting", "blocked":
		s.State, s.Ask = session.NeedsYou, t.ask(a.WaitingFor)
		s.Activity = s.Ask.Text
	case "idle", "done", "completed":
		s.State = session.Finished
		switch {
		case t.APIError:
			s.State = session.Failed
		case t.LastMessage == "" && a.Status == "idle":
			s.State = session.Ready
		}
		s.Activity = session.Line(cmp.Or(t.LastMessage, "Waiting for your first prompt"))
	case "failed":
		s.State, s.Activity = session.Failed, session.Line(cmp.Or(t.LastMessage, "The session failed"))
	case "stopped":
		s.State, s.Activity = session.Finished, "Stopped"
	default: // busy, working, and any newer name for an active session
		s.State, s.Activity, s.Since = session.Working, t.activity(), t.PromptAt
	}
	if s.Since.IsZero() {
		s.Since = s.Started
	}
	return s
}

// transcript returns the parsed end of a session file, or an empty one when it
// cannot be read: the session is still worth listing without its details.
func (s *Source) transcript(id string) transcript {
	path := s.paths[id]
	if path == "" {
		if path = find(id); path == "" {
			return transcript{}
		}
		s.paths[id] = path
	}
	info, err := os.Stat(path)
	if err != nil {
		delete(s.paths, id)
		return transcript{}
	}
	if c, ok := s.cache[id]; ok && c.size == info.Size() && c.mod.Equal(info.ModTime()) {
		return c.t
	}
	t, err := readTranscript(path)
	if err != nil {
		return transcript{}
	}
	s.cache[id] = cached{info.Size(), info.ModTime(), t}
	return t
}

func find(id string) string {
	if id == "" || filepath.Base(id) != id {
		return ""
	}
	hits, _ := filepath.Glob(filepath.Join(configDir(), "projects", "*", id+".jsonl")) // only fails on a bad pattern
	if len(hits) == 0 {
		return ""
	}
	return hits[0]
}
