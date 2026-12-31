package host

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

// server returns a tmux server of its own, which ends with the test.
func server(t *testing.T) *Server {
	t.Helper()
	t.Setenv("AGENTAUT_TMUX", "agentaut-test-"+strings.ToLower(t.Name()))
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	s, err := New()
	if err != nil {
		t.Skip(err)
	}
	t.Cleanup(func() { _, _ = s.run(context.Background(), "kill-server") })
	return s
}

func start(t *testing.T, s *Server, args ...string) string {
	t.Helper()
	name, err := s.Start(t.Context(), Spec{Tool: "shell", ID: "id;", Dir: t.TempDir(), Args: args}, 60, 10)
	if err != nil {
		t.Fatal(err)
	}
	return name
}

func attach(t *testing.T, s *Server, name string) *Term {
	t.Helper()
	term, err := s.Attach(name, 60, 10, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(term.Close)
	return term
}

// waitFor waits until the screen shows the text.
func waitFor(t *testing.T, term *Term, text string) {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for !strings.Contains(ansi.Strip(term.Screen()), text) {
		select {
		case <-term.Changed():
			time.Sleep(5 * time.Millisecond)
		case <-deadline:
			t.Fatalf("no %q on screen:\n%s", text, ansi.Strip(term.Screen()))
		}
	}
}

func TestSessionOutlivesItsView(t *testing.T) {
	s := server(t)
	name := start(t, s, "sh", "-c", `printf '\033]2;✳ Tïtle <|> x\007first\n'; exec cat`)
	term := attach(t, s, name)
	waitFor(t, term, "first")
	for _, r := range "hello ✳" {
		term.Key(uv.Key{Code: r, Text: string(r)})
	}
	waitFor(t, term, "hello ✳")
	term.Close()

	list, err := s.List(t.Context())
	if err != nil || len(list) != 1 {
		t.Fatalf("got %v, %v", list, err)
	}
	if p := list[0]; p.Name != name || p.Tool != "shell" || p.ID != "id;" || p.Dead || p.PID == 0 || p.Title != "✳ Tïtle <|> x" {
		t.Errorf("got %+v", p)
	}
	waitFor(t, attach(t, s, name), "hello ✳")
	if err := s.Stop(t.Context(), name); err != nil {
		t.Fatal(err)
	}
	if list, err := s.List(t.Context()); err != nil || len(list) != 0 {
		t.Errorf("after stop: %v, %v", list, err)
	}
}

func TestArgumentsAreNotReadByAShell(t *testing.T) {
	s := server(t)
	term := attach(t, s, start(t, s, "sh", "-c", `printf '[%s]' "$@"; exec cat`, "sh", "a $HOME `x`", "two;", ";"))
	waitFor(t, term, "[a $HOME `x`][two;][;]")
}

func TestOneWordIsNotReadByAShell(t *testing.T) {
	s := server(t)
	program := filepath.Join(t.TempDir(), "my $HOME program")
	if err := os.WriteFile(program, []byte("#!/bin/sh\necho it runs; exec cat\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	waitFor(t, attach(t, s, start(t, s, program)), "it runs")
}

func TestAFailedStartStaysReadable(t *testing.T) {
	s := server(t)
	name := start(t, s, "sh", "-c", "echo it broke; exit 3")
	waitFor(t, attach(t, s, name), "it broke")
	if list, _ := s.List(t.Context()); len(list) != 1 || !list[0].Dead {
		t.Errorf("got %+v", list)
	}
}

func TestResizeReachesTheProgram(t *testing.T) {
	s := server(t)
	term := attach(t, s, start(t, s, "sh", "-c", `trap 'stty size' WINCH; echo up; while :; do sleep 0.05; done`))
	waitFor(t, term, "up")
	term.Resize(50, 8)
	waitFor(t, term, "8 50")
}

func TestTypingLeavesTheHistory(t *testing.T) {
	s := server(t)
	term := attach(t, s, start(t, s, "sh", "-c", "seq 1 100; exec cat"))
	waitFor(t, term, "100")
	for range 3 {
		term.Mouse(uv.MouseWheelEvent{X: 1, Y: 1, Button: uv.MouseWheelUp})
	}
	waitFor(t, term, "85")
	term.Key(uv.Key{Code: 'z', Text: "z"})
	waitFor(t, term, "z")
	waitFor(t, term, "100")
}

func TestCleanEnv(t *testing.T) {
	env := []string{"A=1", "TMUX=x", "CLAUDE_CODE_USE_BEDROCK=1"}
	if got := cleanEnv(env); !slices.Equal(got, []string{"A=1", "CLAUDE_CODE_USE_BEDROCK=1"}) {
		t.Errorf("got %q", got)
	}
	if got := cleanEnv(append(env, "CLAUDECODE=1")); !slices.Equal(got, []string{"A=1"}) {
		t.Errorf("inside an agent: got %q", got)
	}
}

func TestStartNeedsAFolder(t *testing.T) {
	s := server(t)
	if _, err := s.Start(t.Context(), Spec{Tool: "shell", Dir: os.DevNull, Args: []string{"true"}}, 60, 10); err == nil {
		t.Error("no error")
	}
}
