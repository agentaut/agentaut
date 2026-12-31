package host

import (
	"sync"
	"testing"
	"time"

	"github.com/agentaut/agentaut/internal/session"
)

func TestStateAndNameFromTheTitle(t *testing.T) {
	const quiet, busy = false, true
	for _, c := range []struct {
		tool, title string
		busy, dead  bool
		state       session.State
		name        string
	}{
		{"codex", "[ ! ] Action Required | Update docs | shop", quiet, false, session.NeedsYou, "Update docs"},
		{"codex", "⠇ Update docs | shop", quiet, false, session.Working, "Update docs"},
		{"codex", "Update docs | shop", quiet, false, session.Finished, "Update docs"},
		{"codex", "shop", busy, false, session.Ready, "shop"},
		{"opencode", "OpenCode", quiet, false, session.Ready, "shop"},
		{"opencode", "OC | Add prices", quiet, false, session.Finished, "Add prices"},
		{"opencode", "OC | Add prices", busy, false, session.Working, "Add prices"},
		{"gemini", "◇  Ready (shop)", busy, false, session.Ready, "shop"},
		{"gemini", "✋  Action Required (shop)", quiet, false, session.NeedsYou, "shop"},
		{"claude", "✳ Fix login", quiet, false, session.Ready, "Fix login"},
		{"shell", "vim cart.go", busy, false, session.Ready, "shop"},
		{"agy", "", quiet, true, session.Failed, "shop"},
	} {
		s := Pane{Tool: c.tool, Title: c.title, Dir: "/code/shop", Dead: c.dead}.session(c.busy)
		if s.State != c.state || s.Title != c.name {
			t.Errorf("%s %q: got %s, %q; want %s, %q", c.tool, c.title, s.State, s.Title, c.state, c.name)
		}
	}
}

func TestOwnRedrawIsNotWork(t *testing.T) {
	now := time.Now()
	s := NewSource(&Server{seen: map[string]seen{}, touched: map[string]time.Time{"touched": now.Add(-time.Second), "earlier": now.Add(-time.Minute)}})
	for name, want := range map[string]bool{"touched": false, "earlier": true, "never": true} {
		if got := s.busy(Pane{Name: name, Changed: now}, now); got != want {
			t.Errorf("%s: got %v", name, got)
		}
	}
	if s.busy(Pane{Name: "never", Changed: now.Add(-time.Minute)}, now) {
		t.Error("a quiet session counts as busy")
	}
}

func TestReadsCanOverlap(t *testing.T) {
	srv := server(t)
	start(t, srv, "cat")
	src := NewSource(srv)
	var wait sync.WaitGroup
	for range 8 {
		wait.Go(func() {
			if list, err := src.List(t.Context()); err != nil || len(list) != 1 {
				t.Errorf("got %d sessions, %v", len(list), err)
			}
		})
	}
	wait.Wait()
}
