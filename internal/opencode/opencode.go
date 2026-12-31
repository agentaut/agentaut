// Package opencode lists the OpenCode sessions that are open on this computer.
package opencode

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/agentaut/agentaut/internal/proc"
	"github.com/agentaut/agentaut/internal/session"
)

// Every question to OpenCode starts its program, which takes about 0.3 seconds
// of processor time. So the answer is kept for a while.
const (
	quietEvery = 5 * time.Second
	busyEvery  = 3 * time.Second
)

// Source asks the service that all OpenCode windows share.
type Source struct {
	get     func(ctx context.Context, path string) ([]byte, error)
	windows func() map[string][]proc.Process

	last    []session.Session
	asked   time.Time
	open    string            // the windows at that time
	parents map[string]string // of the sessions that work for another one
}

// New returns a source that uses the installed opencode program.
func New() *Source {
	return &Source{
		get: func(ctx context.Context, path string) ([]byte, error) {
			return exec.CommandContext(ctx, "opencode", "api", "get", path).Output()
		},
		windows: func() map[string][]proc.Process {
			return proc.Windows("opencode", "serve", "api", "run", "web", "acp", "models", "auth", "mcp", "session", "upgrade")
		},
		parents: map[string]string{},
	}
}

type info struct {
	ID       string `json:"id"`
	ParentID string `json:"parentID"`
	Title    string `json:"title"`
	Outcome  string `json:"outcome"`
	Time     struct {
		Created, Updated, Busy, Idle, Viewed int64
	} `json:"time"`
	Location struct {
		Directory string `json:"directory"`
	} `json:"location"`
}

func (i info) working() bool { return i.Time.Busy > i.Time.Idle }

func (i info) touched() int64 { return max(i.Time.Updated, i.Time.Busy, i.Time.Idle, i.Time.Viewed) }

// List implements ui.Source.
func (s *Source) List(ctx context.Context) ([]session.Session, error) {
	windows := s.windows()
	if len(windows) == 0 {
		s.last, s.open = nil, ""
		return nil, nil
	}
	every := quietEvery
	if slices.ContainsFunc(s.last, func(l session.Session) bool { return l.State <= session.Working }) {
		every = busyEvery
	}
	if open := fmt.Sprint(windows); open == s.open && time.Since(s.asked) < every {
		return s.last, nil
	} else {
		s.open, s.asked = open, time.Now()
	}
	var got struct{ Data []info }
	if err := s.read(ctx, "/api/session", &got); err != nil {
		return nil, err
	}
	list := opened(got.Data, windows)
	s.ask(ctx, list)
	for i := range list {
		if list[i].State == session.NeedsYou {
			list[i].Since = time.Now()
			for _, l := range s.last {
				if l.ID == list[i].ID && l.State == session.NeedsYou {
					list[i].Since = l.Since
				}
			}
		}
	}
	s.last = list
	return list, nil
}

func (s *Source) read(ctx context.Context, path string, into any) error {
	data, err := s.get(ctx, path)
	if err == nil {
		err = json.Unmarshal(data, into)
	}
	if err != nil {
		return errors.New("OpenCode did not list its sessions")
	}
	return nil
}

// opened returns the sessions that the windows show. OpenCode lists every
// session it ever had and does not say which window shows which one. So it is
// the latest ones of a folder, as many as it has windows, and only if they were
// used since a window opened there.
func opened(all []info, windows map[string][]proc.Process) []session.Session {
	slices.SortStableFunc(all, func(a, b info) int { return cmp.Compare(b.touched(), a.touched()) })
	var out []session.Session
	taken := map[string]int{}
	for _, i := range all {
		dir := i.Location.Directory
		open := windows[dir]
		if i.ParentID != "" || taken[dir] >= len(open) {
			continue
		}
		first := slices.MinFunc(open, func(a, b proc.Process) int { return a.Started.Compare(b.Started) })
		if time.UnixMilli(i.touched()).Before(first.Started) {
			continue
		}
		taken[dir]++
		one := session.Session{
			ID: i.ID, Tool: session.OpenCode, Dir: dir, Title: session.Line(i.Title),
			Started: time.UnixMilli(i.Time.Created), Since: time.UnixMilli(max(i.Time.Busy, i.Time.Idle, i.Time.Created)),
		}
		if len(open) == 1 {
			one.PID = open[0].PID
		}
		switch {
		case i.working():
			one.State, one.Activity = session.Working, "Working"
		case i.Outcome == "failed":
			one.State, one.Activity = session.Failed, "The last turn failed"
		case i.Outcome != "":
			one.State = session.Finished
		default:
			one.State = session.Ready
		}
		if one.Title == "" {
			one.Title = "New session"
		}
		out = append(out, one)
	}
	return out
}

type permission struct {
	SessionID string   `json:"sessionID"`
	Action    string   `json:"action"`
	Resources []string `json:"resources"`
}

type form struct {
	SessionID string `json:"sessionID"`
	Title     string `json:"title"`
	Fields    []struct {
		Title       string `json:"title"`
		Description string `json:"description"`
		Options     []struct {
			Label string `json:"label"`
		} `json:"options"`
	} `json:"fields"`
}

// ask marks the working sessions that wait for an answer. OpenCode counts them
// as busy, so only those are looked at. What cannot be read stays "working".
func (s *Source) ask(ctx context.Context, list []session.Session) {
	dirs := map[string]bool{}
	for _, l := range list {
		if l.State == session.Working {
			dirs[l.Dir] = true
		}
	}
	for dir := range dirs {
		in := "?location%5Bdirectory%5D=" + url.QueryEscape(dir)
		var permissions struct{ Data []permission }
		var forms struct{ Data []form }
		var wait sync.WaitGroup
		wait.Go(func() { _ = s.read(ctx, "/api/permission/request"+in, &permissions) })
		wait.Go(func() { _ = s.read(ctx, "/api/form"+in, &forms) })
		wait.Wait()
		for _, p := range permissions.Data {
			s.mark(ctx, list, p.SessionID, "Waiting for approval", session.Ask{Text: session.Line("Allow " + p.Action + "? " + strings.Join(p.Resources, ", "))})
		}
		for _, f := range forms.Data {
			a := session.Ask{Text: session.Line(f.Title)}
			if len(f.Fields) > 0 {
				q := f.Fields[0]
				a.Text = session.Line(cmp.Or(q.Description, q.Title, f.Title))
				for _, o := range q.Options {
					a.Options = append(a.Options, session.Line(o.Label))
				}
			}
			s.mark(ctx, list, f.SessionID, "Waiting for your answer", a)
		}
	}
}

func (s *Source) mark(ctx context.Context, list []session.Session, id, activity string, a session.Ask) {
	for range 4 { // a session can work for another one, a few levels deep
		for i := range list {
			if list[i].ID == id {
				list[i].State, list[i].Activity, list[i].Ask = session.NeedsYou, activity, &a
				return
			}
		}
		if _, known := s.parents[id]; !known {
			var got struct{ Data info }
			if s.read(ctx, "/api/session/"+url.PathEscape(id), &got) != nil {
				return
			}
			s.parents[id] = got.Data.ParentID
		}
		if id = s.parents[id]; id == "" {
			return
		}
	}
}
