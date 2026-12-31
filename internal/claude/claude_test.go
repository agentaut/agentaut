package claude

import (
	"bufio"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/agentaut/agentaut/internal/session"
)

const (
	prompt   = `{"type":"user","timestamp":"2026-12-31T10:00:00Z","message":{"content":"do it"}}` + "\n" + `{"type":"last-prompt","lastPrompt":"do it"}`
	reply    = `{"type":"assistant","timestamp":"2026-12-31T10:01:00Z","message":{"content":[{"type":"text","text":"All done"}]}}`
	apiError = `{"type":"assistant","isApiErrorMessage":true,"timestamp":"2026-12-31T10:01:00Z","message":{"content":[{"type":"text","text":"API Error: lost"}]}}`
	bash     = `{"type":"assistant","timestamp":"2026-12-31T10:01:00Z","message":{"content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"rm old.txt","description":"Remove a file"}}]}}`
	bashDone = `{"type":"user","timestamp":"2026-12-31T10:02:00Z","message":{"content":[{"type":"tool_result","tool_use_id":"t1"}]}}`
	question = `{"type":"assistant","timestamp":"2026-12-31T10:01:00Z","message":{"content":[{"type":"tool_use","id":"t2","name":"AskUserQuestion","input":{"questions":[{"question":"Which one?","options":[{"label":"A"},{"label":"B"}]}]}}]}}`
	subagent = `{"type":"assistant","isSidechain":true,"message":{"content":[{"type":"text","text":"hidden"}]}}`
	title    = `{"type":"ai-title","aiTitle":"Clean up"}`
)

func parse(t *testing.T, lines ...string) transcript {
	t.Helper()
	tr, err := parseTranscript(bufio.NewReader(strings.NewReader(strings.Join(lines, "\n"))))
	if err != nil {
		t.Fatal(err)
	}
	return tr
}

func TestStates(t *testing.T) {
	for _, c := range []struct {
		name     string
		agent    agent
		lines    []string
		state    session.State
		activity string
	}{
		{"new", agent{Status: "idle"}, nil, session.Ready, "Waiting for your first prompt"},
		{"thinking", agent{Status: "busy"}, []string{prompt}, session.Working, "Thinking"},
		{"running a tool", agent{Status: "busy"}, []string{prompt, bash}, session.Working, "Remove a file"},
		{"tool finished", agent{Status: "busy"}, []string{prompt, bash, bashDone}, session.Working, "Thinking"},
		{"permission shows the exact command", agent{Status: "waiting", WaitingFor: "permission prompt"}, []string{prompt, bash}, session.NeedsYou, "Allow Bash? rm old.txt"},
		{"question", agent{Status: "waiting", WaitingFor: "input needed"}, []string{prompt, question}, session.NeedsYou, "Which one?"},
		{"waiting without details", agent{Status: "waiting"}, nil, session.NeedsYou, "Waiting for your answer"},
		{"finished", agent{Status: "idle"}, []string{prompt, reply, subagent}, session.Finished, "All done"},
		{"API error", agent{Status: "idle"}, []string{prompt, apiError}, session.Failed, "API Error: lost"},
		{"working again after an error", agent{Status: "busy"}, []string{prompt, apiError, prompt}, session.Working, "Thinking"},
		{"background asks", agent{Kind: "background", State: "blocked"}, []string{prompt, question}, session.NeedsYou, "Which one?"},
		{"background failed", agent{Kind: "background", State: "failed"}, nil, session.Failed, "The session failed"},
		{"background done", agent{Kind: "background", State: "done"}, []string{prompt, reply}, session.Finished, "All done"},
		{"half-written last line", agent{Status: "idle"}, []string{prompt, reply, `{"type":"assist`}, session.Finished, "All done"},
	} {
		got := build(c.agent, parse(t, c.lines...))
		if got.State != c.state || got.Activity != c.activity {
			t.Errorf("%s: got %s, %q; want %s, %q", c.name, got.State, got.Activity, c.state, c.activity)
		}
		if (got.Ask != nil) != (c.state == session.NeedsYou) {
			t.Errorf("%s: ask = %v", c.name, got.Ask)
		}
	}
}

func TestQuestionOptionsAndTitle(t *testing.T) {
	s := build(agent{Name: "work-2f", Status: "waiting"}, parse(t, title, prompt, question))
	if s.Title != "Clean up" {
		t.Errorf("title = %q", s.Title)
	}
	if !slices.Equal(s.Ask.Options, []string{"A", "B"}) {
		t.Errorf("options = %q", s.Ask.Options)
	}
}

func TestLongTranscriptReadsTheEnd(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	filler := `{"type":"attachment","x":"` + strings.Repeat("y", 1000) + `"}` + "\n"
	body := prompt + "\n" + strings.Repeat(filler, 2*tailSize/len(filler)) + reply + "\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	tr, err := readTranscript(path)
	if err != nil || tr.LastMessage != "All done" {
		t.Fatalf("got %q, %v", tr.LastMessage, err)
	}
	if tr.LastPrompt != "" {
		t.Error("read the whole file instead of the end")
	}
}

func TestOnlyAnIdleSessionIsReleased(t *testing.T) {
	s := session.Session{ID: "a", PID: 42}
	for _, c := range []struct {
		a    agent
		want bool
	}{
		{agent{SessionID: "a", PID: 42, Kind: "interactive", Status: "idle"}, true},
		{agent{SessionID: "a", PID: 42, Kind: "interactive", Status: "busy"}, false},
		{agent{SessionID: "a", PID: 42, Kind: "interactive", Status: "waiting"}, false},
		{agent{SessionID: "a", PID: 43, Kind: "interactive", Status: "idle"}, false}, // another process now
		{agent{SessionID: "b", PID: 42, Kind: "interactive", Status: "idle"}, false}, // another session now
		{agent{SessionID: "a", PID: 42, Kind: "background", Status: "idle"}, false},
	} {
		if got := releasable([]agent{c.a}, s); got != c.want {
			t.Errorf("%+v: got %v", c.a, got)
		}
	}
	if releasable(nil, session.Session{}) {
		t.Error("a session without a process was released")
	}
}
