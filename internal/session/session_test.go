package session

import (
	"testing"
	"time"
)

func TestCleanRemovesTerminalControl(t *testing.T) {
	for in, want := range map[string]string{
		"\x1b[31mred\x1b[0m":                     "red",
		"copy\x1b]52;c;aGk=\x07 me":              "copy me",
		"title\x1b]0;fake\x1b\\ end":             "title end",
		"back\b\b\rspace":                        "backspace",
		"  two\nlines\t. ":                       "two\nlines  .",
		"flip\u202eped":                          "flipped",
		"\u0939\u093f\u0928\u094d\u0926\u0940 ✓": "\u0939\u093f\u0928\u094d\u0926\u0940 ✓",
	} {
		if got := Clean(in); got != want {
			t.Errorf("Clean(%q) = %q, want %q", in, got, want)
		}
	}
	if got := Line("a\n\n  b"); got != "a b" {
		t.Errorf("Line = %q", got)
	}
}

func TestSortPutsNeedsYouFirstThenNewest(t *testing.T) {
	at := func(m int) time.Time { return time.Unix(int64(m)*60, 0) }
	list := []Session{
		{ID: "failed", State: Failed, Since: at(9)},
		{ID: "old", State: Working, Since: at(1)},
		{ID: "ask", State: NeedsYou, Since: at(0)},
		{ID: "new", State: Working, Since: at(5)},
		{ID: "done", State: Finished, Since: at(8)},
	}
	Sort(list)
	for i, want := range []string{"ask", "new", "old", "done", "failed"} {
		if list[i].ID != want {
			t.Fatalf("position %d is %s, want %s", i, list[i].ID, want)
		}
	}
}

func TestMergeJoinsHostedSessions(t *testing.T) {
	got := Merge([]Session{
		{ID: "a", Tool: Claude, PID: 1, Host: "h1"},
		{ID: "old", Tool: Claude, PID: 2, Host: "h2"},
		{ID: "h3", Tool: Codex, Title: "Update the do…", Dir: "/w", Host: "h3"},
		{ID: "h4", Tool: Shell, Host: "h4"},
		{ID: "a", Tool: Claude, PID: 9, State: Working},
		{ID: "new", Tool: Claude, PID: 2},
		{ID: "x", Tool: Codex, Title: "Update the docs", Dir: "/w"},
		{ID: "y", Tool: Codex, Title: "Update the docs", Dir: "/other"},
		{ID: "z", Tool: Claude, PID: 5},
	})
	want := map[string]string{"a": "h1", "new": "h2", "x": "h3", "y": "", "z": "", "h4": "h4"}
	if len(got) != len(want) {
		t.Errorf("got %d sessions, want %d", len(got), len(want))
	}
	for _, s := range got {
		if h, ok := want[s.ID]; !ok || h != s.Host {
			t.Errorf("%s runs in %q, want %q", s.ID, s.Host, h)
		}
	}
}
