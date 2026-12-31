// Package codex reads Codex sessions from the background service that Codex
// windows share.
package codex

import (
	"cmp"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/agentaut/agentaut/internal/proc"
	"github.com/agentaut/agentaut/internal/session"
)

// Source lists Codex sessions. It is not safe for concurrent use.
type Source struct {
	socket  string
	version string
	client  *client
	turns   map[string]cachedTurn
}

type cachedTurn struct {
	thread thread
	turn   *turn
}

// New returns a Source for the user's own Codex service. AGENTAUT_CODEX_SOCKET
// points it at another one.
func New(version string) *Source {
	return &Source{socket: cmp.Or(os.Getenv("AGENTAUT_CODEX_SOCKET"), defaultSocket()), version: version, turns: map[string]cachedTurn{}}
}

func defaultSocket() string {
	root := os.Getenv("CODEX_HOME")
	if root == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		root = filepath.Join(home, ".codex")
	}
	return filepath.Join(root, "app-server-control", "app-server-control.sock")
}

type status struct {
	Type  string   `json:"type"` // notLoaded, idle, active, systemError
	Flags []string `json:"activeFlags"`
}

type thread struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	Preview    string  `json:"preview"`
	Cwd        string  `json:"cwd"`
	Status     status  `json:"status"`
	Ephemeral  bool    `json:"ephemeral"`
	Originator string  `json:"originator"`
	ParentID   *string `json:"parentThreadId"`
	CreatedAt  int64   `json:"createdAt"`
	UpdatedAt  int64   `json:"updatedAt"`
}

type turn struct {
	Status      string `json:"status"` // completed, interrupted, failed, inProgress
	StartedAt   int64  `json:"startedAt"`
	CompletedAt int64  `json:"completedAt"`
	Items       []item `json:"items"`
	Error       *struct {
		Message string `json:"message"`
	} `json:"error"`
}

type item struct {
	Type    string `json:"type"`
	Text    string `json:"text"`
	Command string `json:"command"`
	Tool    string `json:"tool"`
	Server  string `json:"server"`
	Query   string `json:"query"`
	Status  string `json:"status"`
	Content []struct {
		Text string `json:"text"`
	} `json:"content"`
	Changes []struct {
		Path string `json:"path"`
	} `json:"changes"`
}

// List returns the sessions that are open now. When the service is not
// running, no Codex window is open and the list is empty.
func (s *Source) List(ctx context.Context) ([]session.Session, error) {
	reused := s.client != nil
	list, err := s.list(ctx)
	var refused *rpcError
	if err != nil && !errors.As(err, &refused) {
		s.Close()
		if reused && ctx.Err() == nil { // the service may have restarted
			list, err = s.list(ctx)
		}
	}
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ECONNREFUSED) {
		return nil, nil
	}
	return list, err
}

// Close drops the connection. List opens a new one when needed.
func (s *Source) Close() {
	if s.client != nil {
		s.client.close()
		s.client = nil
	}
}

func (s *Source) list(ctx context.Context) ([]session.Session, error) {
	if s.client == nil {
		// The socket is a link to a path that can be too long to dial directly.
		path, err := filepath.EvalSymlinks(s.socket)
		if errors.Is(err, fs.ErrNotExist) {
			path = s.socket // Linux refuses the dial, which List reads as "not running"
		} else if err != nil {
			return nil, err
		}
		if s.client, err = dial(ctx, path, s.version); err != nil {
			s.client = nil
			return nil, err
		}
	}
	var loaded struct {
		Data []string `json:"data"`
	}
	if err := s.client.call(ctx, "thread/loaded/list", struct{}{}, &loaded); err != nil {
		return nil, err
	}
	var list []entry
	var refused *rpcError
	for _, id := range loaded.Data {
		var read struct {
			Thread thread `json:"thread"`
		}
		err := s.client.call(ctx, "thread/read", map[string]any{"threadId": id}, &read)
		if errors.As(err, &refused) {
			continue // it closed between the two calls
		}
		if err != nil {
			return nil, err
		}
		t := read.Thread
		// Ephemeral threads are Codex's own helpers, such as the one that writes
		// titles. Threads with a parent are subagents of a listed session.
		if t.Ephemeral || t.ParentID != nil || t.Status.Type == "notLoaded" {
			continue
		}
		last, err := s.lastTurn(ctx, t)
		if err != nil {
			return nil, err
		}
		list = append(list, entry{t, build(t, last)})
	}
	for id := range s.turns {
		if !slices.Contains(loaded.Data, id) {
			delete(s.turns, id)
		}
	}
	return dropClosed(list, proc.Windows("codex", "app-server", "exec", "mcp-server")), nil
}

type entry struct {
	thread  thread
	session session.Session
}

// dropClosed removes sessions that ended with their terminal window. The
// service keeps those loaded for a while. A session that still works or waits
// stays listed, since it is not over.
func dropClosed(list []entry, open map[string][]proc.Process) []session.Session {
	known := map[string]bool{}
	for _, e := range list {
		known[e.thread.Cwd] = true
	}
	unknown := false // a window whose folder matches no session could show any of them
	for dir := range open {
		unknown = unknown || !known[dir]
	}
	var out []session.Session
	for _, e := range list {
		over := e.session.State != session.NeedsYou && e.session.State != session.Working
		if over && e.thread.Originator == "codex-tui" && len(open[e.thread.Cwd]) == 0 && !unknown {
			continue
		}
		out = append(out, e.session)
	}
	return out
}

func (s *Source) lastTurn(ctx context.Context, t thread) (*turn, error) {
	if c, ok := s.turns[t.ID]; ok && t.Status.Type != "active" && c.thread.Status.Type == t.Status.Type && c.thread.UpdatedAt == t.UpdatedAt {
		return c.turn, nil
	}
	var page struct {
		Data []turn `json:"data"`
	}
	params := map[string]any{"threadId": t.ID, "limit": 1, "sortDirection": "desc", "itemsView": "full"}
	err := s.client.call(ctx, "thread/turns/list", params, &page)
	var refused *rpcError
	if errors.As(err, &refused) {
		return nil, nil // a new session has no turns to read yet
	}
	if err != nil {
		return nil, err
	}
	var last *turn
	if len(page.Data) > 0 {
		last = &page.Data[0]
	}
	s.turns[t.ID] = cachedTurn{t, last}
	return last, nil
}

func build(t thread, last *turn) session.Session {
	s := session.Session{
		ID:       t.ID,
		Tool:     session.Codex,
		Title:    session.Line(cmp.Or(t.Name, t.Preview, filepath.Base(t.Cwd))),
		Dir:      session.Line(t.Cwd),
		State:    session.Ready,
		Activity: "Waiting for your first prompt",
		Started:  time.Unix(t.CreatedAt, 0),
		Since:    time.Unix(t.UpdatedAt, 0),
	}
	if last != nil {
		for _, it := range last.Items {
			switch {
			case it.Type == "agentMessage" && it.Text != "":
				s.LastMessage = session.Clean(it.Text)
			case it.Type == "userMessage" && len(it.Content) > 0:
				s.LastPrompt = session.Clean(it.Content[0].Text)
			}
		}
	}
	switch {
	case t.Status.Type == "systemError":
		s.State, s.Activity = session.Failed, "Codex reported a system error"
	case t.Status.Type == "active" && slices.Contains(t.Status.Flags, "waitingOnApproval"):
		s.State, s.Ask = session.NeedsYou, &session.Ask{Text: "Waiting for your approval"}
	case t.Status.Type == "active" && len(t.Status.Flags) > 0:
		s.State, s.Ask = session.NeedsYou, &session.Ask{Text: "Waiting for your answer"}
	case t.Status.Type == "active":
		s.State, s.Activity = session.Working, last.activity()
		if last != nil && last.StartedAt > 0 {
			s.Since = time.Unix(last.StartedAt, 0)
		}
	case last != nil && last.Status == "failed":
		s.State, s.Activity = session.Failed, "The last turn failed"
		if last.Error != nil {
			s.Activity = session.Line(last.Error.Message)
		}
	case last != nil:
		s.State, s.Activity = session.Finished, session.Line(cmp.Or(s.LastMessage, "Done"))
		if last.Status == "interrupted" {
			s.Activity = "Stopped"
		}
	}
	if s.Ask != nil {
		s.Activity = s.Ask.Text
	}
	return s
}

// shellWrap matches the login shell that Codex puts around every command.
var shellWrap = regexp.MustCompile(`(?s)^\S*sh -l?c '(.*)'$`)

func (t *turn) activity() string {
	if t == nil || len(t.Items) == 0 {
		return "Thinking"
	}
	it := t.Items[len(t.Items)-1]
	if it.Status != "" && it.Status != "inProgress" {
		return "Thinking"
	}
	switch it.Type {
	case "commandExecution":
		cmd := it.Command
		if m := shellWrap.FindStringSubmatch(cmd); m != nil {
			cmd = strings.ReplaceAll(m[1], `'\''`, `'`)
		}
		return "Running " + session.Line(cmd)
	case "fileChange":
		if len(it.Changes) > 0 {
			return "Editing " + session.Line(filepath.Base(it.Changes[0].Path))
		}
	case "mcpToolCall":
		return session.Line("Using " + it.Tool + " (" + it.Server + ")")
	case "webSearch":
		return "Searching the web"
	case "agentMessage":
		if it.Text != "" {
			return session.Line(it.Text)
		}
	}
	return "Thinking"
}
