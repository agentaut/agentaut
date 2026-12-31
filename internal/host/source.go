package host

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/agentaut/agentaut/internal/session"
)

// Source lists the sessions that run here, with what can be seen from outside.
type Source struct{ *Server }

// seen is the state a session was last listed with, and since when.
type seen struct {
	state session.State
	since time.Time
}

// NewSource returns the sessions of a server.
func NewSource(s *Server) Source { return Source{s} }

// List implements ui.Source.
func (s Source) List(ctx context.Context) ([]session.Session, error) {
	panes, err := s.Server.List(ctx)
	if err != nil {
		return nil, err
	}
	hostname, _ := os.Hostname()
	list := make([]session.Session, len(panes))
	for i, p := range panes {
		if p.Title == hostname { // what tmux uses until the program sets a title
			p.Title = ""
		}
		now := time.Now()
		sess := p.session(s.busy(p, now))
		sess.Since = s.since(p, sess.State, now)
		list[i] = sess
	}
	return list, nil
}

// since returns when a session's state began.
func (s Source) since(p Pane, state session.State, now time.Time) time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	last, ok := s.seen[p.Name]
	switch {
	case !ok:
		last = seen{state, p.Changed}
	case last.state != state:
		last = seen{state, now}
	}
	s.seen[p.Name] = last
	return last.since
}

// busyFor is how long after its last output a program still counts as working,
// for tools that do not show their state in the title.
const busyFor = 3 * time.Second

// redraw is how long a program may take to draw after Agentaut touched it.
// tmux tells the time of the last output in whole seconds.
const redraw = 2 * time.Second

func (s Source) busy(p Pane, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return now.Sub(p.Changed) < busyFor && p.Changed.Sub(s.touched[p.Name]) > redraw
}

func (p Pane) session(busy bool) session.Session {
	s := session.Session{ID: p.ID, Tool: session.Tool(p.Tool), Dir: p.Dir, PID: p.PID, Host: p.Name, Ended: p.Dead, Started: p.Started}
	if s.ID == "" {
		s.ID = p.Name
	}
	title := session.Line(p.Title)
	first, _, _ := strings.Cut(title, " ")
	spinning := len([]rune(first)) == 1 && first >= "⠀" && first <= "⣿"
	switch {
	case p.Dead:
		s.State, s.Activity = session.Failed, "The program ended with an error"
	case strings.Contains(title, "Action Required"):
		s.State, s.Activity = session.NeedsYou, "Waiting for your answer"
	case spinning, strings.Contains(title, "Working"):
		s.State, s.Activity = session.Working, "Working"
	case s.Tool == session.Codex && strings.Contains(title, " | "):
		s.State = session.Finished
	case s.Tool != session.Shell && s.Tool != session.Codex && s.Tool != session.Gemini && busy:
		s.State, s.Activity = session.Working, "Working"
	case strings.HasPrefix(title, "OC | "): // OpenCode names a session after the first prompt
		s.State = session.Finished
	default:
		s.State = session.Ready
	}
	s.Title = name(s.Tool, title, p.Dir)
	return s
}

// name takes the session's name out of the window title. Codex writes
// "[ ! ] Action Required | name | folder", OpenCode "OC | name".
func name(tool session.Tool, title, dir string) string {
	folder := filepath.Base(dir)
	best := ""
	for part := range strings.SplitSeq(title, " | ") {
		part = strings.TrimSpace(strings.TrimLeftFunc(part, func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '~' && r != '/'
		}))
		switch {
		case part == "", part == "OC", part == folder, strings.HasPrefix(part, "Action Required"), strings.HasPrefix(part, "Ready"), strings.HasPrefix(part, "Working"),
			part == "Claude Code", part == "OpenCode":
		case best == "":
			best = part
		}
	}
	if best == "" || tool == session.Shell {
		return folder
	}
	return best
}
