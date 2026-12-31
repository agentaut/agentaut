package ui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/agentaut/agentaut/internal/session"
)

func screen(t *testing.T, w, h int, list []session.Session) *model {
	t.Helper()
	m := newModel([]Source{Demo{}})
	m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	m.Update(listMsg{list: list})
	return m
}

func demo(t *testing.T) []session.Session {
	t.Helper()
	list, err := Demo{}.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func press(m *model, keys ...tea.KeyPressMsg) {
	for _, k := range keys {
		m.Update(k)
	}
}

func char(r rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: r, Text: string(r)} }

func TestScreenAlwaysFillsTheWindowExactly(t *testing.T) {
	wide := demo(t)
	for i := range wide {
		wide[i].Title = strings.Repeat("日本語 ✓ very long title ", 8)
		wide[i].LastMessage = strings.Repeat("words and 漢字 and\nlines ", 60)
		wide[i].Activity = wide[i].Title
	}
	for name, list := range map[string][]session.Session{"demo": demo(t), "long": wide, "empty": nil} {
		for w := 1; w <= 210; w += 11 {
			t.Run(fmt.Sprint(name, w), func(t *testing.T) {
				t.Parallel()
				for h := 1; h <= 60; h += 6 {
					m := screen(t, w, h, slices.Clone(list))
					for _, help := range []bool{false, true} {
						m.help = help && w >= minWidth && h >= 16
						lines := strings.Split(m.render(), "\n")
						if len(lines) != h {
							t.Fatalf("height %d: %d lines", h, len(lines))
						}
						for i, l := range lines {
							if got := ansi.StringWidth(l); got != w {
								t.Fatalf("height %d help=%v: line %d is %d wide: %q", h, m.help, i, got, ansi.Strip(l))
							}
						}
					}
				}
			})
		}
	}
}

func TestTabVisitsOnlySessionsThatNeedYou(t *testing.T) {
	m := screen(t, 120, 40, demo(t))
	press(m, tea.KeyPressMsg{Code: tea.KeyEnd})
	seen := map[string]bool{}
	for range 4 {
		press(m, tea.KeyPressMsg{Code: tea.KeyTab})
		s, _ := m.current()
		if s.State != session.NeedsYou {
			t.Fatalf("tab stopped at %s, which is %s", s.Title, s.State)
		}
		seen[s.ID] = true
	}
	if len(seen) != 2 {
		t.Fatalf("visited %d sessions, want 2", len(seen))
	}
}

func TestSelectionFollowsItsSession(t *testing.T) {
	list := demo(t)
	m := screen(t, 120, 40, list)
	press(m, tea.KeyPressMsg{Code: tea.KeyDown}, tea.KeyPressMsg{Code: tea.KeyDown})
	before, _ := m.current()
	for i := range list {
		if list[i].ID == before.ID {
			list[i].State = session.Finished
		}
	}
	m.Update(listMsg{list: list})
	if after, _ := m.current(); after.ID != before.ID {
		t.Fatalf("selection moved from %s to %s", before.ID, after.ID)
	}
	m.Update(listMsg{list: list[:1]})
	if _, ok := m.current(); !ok {
		t.Fatal("nothing selected after the session closed")
	}
}

func TestSearch(t *testing.T) {
	m := screen(t, 120, 40, demo(t))
	press(m, char('/'))
	for _, r := range "codex q" { // q types a letter here, it must not quit
		press(m, char(r))
	}
	if m.search.Value() != "codex q" || len(m.shown) != 0 {
		t.Fatalf("search %q shows %d", m.search.Value(), len(m.shown))
	}
	press(m, tea.KeyPressMsg{Code: tea.KeyBackspace}, tea.KeyPressMsg{Code: tea.KeyBackspace}, tea.KeyPressMsg{Code: tea.KeyEnter})
	if len(m.shown) != 3 {
		t.Fatalf("codex shows %d sessions, want 3", len(m.shown))
	}
	press(m, tea.KeyPressMsg{Code: tea.KeyEscape})
	if len(m.shown) != 6 {
		t.Fatalf("esc shows %d sessions, want 6", len(m.shown))
	}
}

func TestSearchSelectsTheFirstMatch(t *testing.T) {
	list := []session.Session{
		{ID: "1", Tool: session.Codex, Title: "create one", State: session.NeedsYou},
		{ID: "2", Tool: session.Claude, Title: "create two", State: session.Finished},
		{ID: "3", Tool: session.Codex, Title: "other", State: session.Finished},
	}
	m := screen(t, 120, 30, list)
	press(m, char('G'), char('/'))
	for _, r := range "create" {
		press(m, char(r))
	}
	if s, _ := m.current(); s.ID != "1" {
		t.Errorf("selected %q, want the first match", s.Title)
	}
}

func TestClickSelectsTheSessionUnderTheMouse(t *testing.T) {
	for _, h := range []int{14, 24, 40} { // 14 rows makes the list scroll
		m := screen(t, 120, h, demo(t))
		press(m, tea.KeyPressMsg{Code: tea.KeyEnd})
		for y, l := range strings.Split(ansi.Strip(m.render()), "\n") {
			i := m.sessionAt(5, y)
			for j, s := range m.shown {
				left := string([]rune(l)[:min(len([]rune(l)), 60)])
				if strings.Contains(left, s.Title) && i != j {
					t.Errorf("height %d line %d shows %q but a click selects %d", h, y, s.Title, i)
				}
			}
		}
	}
}

func TestErrorKeepsTheLastList(t *testing.T) {
	m := screen(t, 120, 40, demo(t))
	m.Update(listMsg{err: errors.New("claude agents: broke")})
	if len(m.shown) != 6 || !strings.Contains(ansi.Strip(m.render()), "claude agents: broke") {
		t.Fatal("an error must be shown and must not empty the list")
	}
}

func TestSpinnerRunsOnlyWhileSomethingWorks(t *testing.T) {
	m := screen(t, 120, 40, demo(t))
	if !m.animating {
		t.Fatal("no spinner while working")
	}
	var idle []session.Session
	for _, s := range demo(t) {
		if s.State != session.Working {
			idle = append(idle, s)
		}
	}
	m.Update(listMsg{list: idle})
	m.Update(frameMsg{})
	if m.animating {
		t.Fatal("spinner still wakes the program with nothing working")
	}
}

func TestAge(t *testing.T) {
	for d, want := range map[time.Duration]string{0: "0s", -time.Second: "0s", 45 * time.Second: "45s", 90 * time.Second: "1m", 5 * time.Hour: "5h", 73 * time.Hour: "3d"} {
		if got := age(d); got != want {
			t.Errorf("age(%s) = %s, want %s", d, got, want)
		}
	}
}
