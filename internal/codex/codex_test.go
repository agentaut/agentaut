package codex

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/agentaut/agentaut/internal/session"
)

// fakeService answers like the Codex background service, with a notification
// before every answer, as the real one sends them at any time.
func fakeService(t *testing.T, socket string, threads map[string]string, turns map[string]string) *http.Server {
	t.Helper()
	l, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		for {
			_, b, err := conn.Read(r.Context())
			if err != nil {
				return
			}
			var q struct {
				ID     *int
				Method string
				Params struct{ ThreadID string }
			}
			if json.Unmarshal(b, &q) != nil || q.ID == nil {
				continue
			}
			answer := map[string]any{"id": *q.ID}
			switch q.Method {
			case "initialize":
				answer["result"] = map[string]any{}
			case "thread/loaded/list":
				ids := []string{}
				for id := range threads {
					ids = append(ids, id)
				}
				answer["result"] = map[string]any{"data": ids}
			case "thread/read":
				answer["result"] = map[string]any{"thread": json.RawMessage(threads[q.Params.ThreadID])}
			case "thread/turns/list":
				if turn, ok := turns[q.Params.ThreadID]; ok {
					answer["result"] = map[string]any{"data": []json.RawMessage{json.RawMessage(turn)}}
				} else {
					answer["error"] = map[string]any{"code": -32600, "message": "no turns"}
				}
			default:
				t.Errorf("agentaut must only read, but called %s", q.Method)
			}
			b, _ = json.Marshal(answer)
			_ = conn.Write(r.Context(), websocket.MessageText, []byte(`{"method":"thread/status/changed","params":{}}`))
			_ = conn.Write(r.Context(), websocket.MessageText, b)
		}
	})}
	go srv.Serve(l)
	t.Cleanup(func() { srv.Close() })
	return srv
}

func list(t *testing.T, s *Source) map[string]session.Session {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	got, err := s.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]session.Session{}
	for _, x := range got {
		byID[x.ID] = x
	}
	return byID
}

func TestStates(t *testing.T) {
	socket := filepath.Join(t.TempDir(), "s")
	fakeService(t, socket, map[string]string{
		"new":      `{"id":"new","cwd":"/w/app","status":{"type":"idle"}}`,
		"run":      `{"id":"run","name":"Run it","status":{"type":"active","activeFlags":[]}}`,
		"approve":  `{"id":"approve","status":{"type":"active","activeFlags":["waitingOnApproval"]}}`,
		"answer":   `{"id":"answer","status":{"type":"active","activeFlags":["waitingOnUserInput"]}}`,
		"done":     `{"id":"done","preview":"first prompt","status":{"type":"idle"}}`,
		"bad":      `{"id":"bad","status":{"type":"idle"}}`,
		"broken":   `{"id":"broken","status":{"type":"systemError"}}`,
		"helper":   `{"id":"helper","ephemeral":true,"status":{"type":"idle"}}`,
		"subagent": `{"id":"subagent","parentThreadId":"run","status":{"type":"idle"}}`,
	}, map[string]string{
		"run":  `{"status":"inProgress","startedAt":100,"items":[{"type":"userMessage","content":[{"text":"go"}]},{"type":"commandExecution","status":"inProgress","command":"/usr/bin/zsh -lc 'go test ./...'"}]}`,
		"done": `{"status":"completed","items":[{"type":"agentMessage","text":"Ready to ship"}]}`,
		"bad":  `{"status":"failed","error":{"message":"usage limit reached"},"items":[]}`,
	})
	got := list(t, &Source{socket: socket, turns: map[string]cachedTurn{}})
	want := map[string]struct {
		state    session.State
		activity string
		title    string
	}{
		"new":     {session.Ready, "Waiting for your first prompt", "app"},
		"run":     {session.Working, "Running go test ./...", "Run it"},
		"approve": {session.NeedsYou, "Waiting for your approval", "."},
		"answer":  {session.NeedsYou, "Waiting for your answer", "."},
		"done":    {session.Finished, "Ready to ship", "first prompt"},
		"bad":     {session.Failed, "usage limit reached", "."},
		"broken":  {session.Failed, "Codex reported a system error", "."},
	}
	if len(got) != len(want) {
		t.Errorf("listed %d sessions, want %d", len(got), len(want))
	}
	for id, w := range want {
		if g := got[id]; g.State != w.state || g.Activity != w.activity || g.Title != w.title {
			t.Errorf("%s: got %s, %q, %q; want %s, %q, %q", id, g.State, g.Activity, g.Title, w.state, w.activity, w.title)
		}
	}
}

func TestServiceMissingThenRestarted(t *testing.T) {
	socket := filepath.Join(t.TempDir(), "s")
	s := &Source{socket: socket, turns: map[string]cachedTurn{}}
	if got := list(t, s); len(got) != 0 {
		t.Fatalf("no service, but listed %v", got)
	}
	threads := map[string]string{"a": `{"id":"a","status":{"type":"idle"}}`}
	first := fakeService(t, socket, threads, nil)
	if got := list(t, s); len(got) != 1 {
		t.Fatalf("listed %d sessions, want 1", len(got))
	}
	first.Close()
	s.client.close() // Server.Close leaves upgraded connections open
	if got := list(t, s); len(got) != 0 {
		t.Fatalf("service stopped, but listed %v", got)
	}
	fakeService(t, socket, threads, nil)
	if got := list(t, s); len(got) != 1 {
		t.Fatalf("listed %d sessions after the restart, want 1", len(got))
	}
}

func TestIsWindow(t *testing.T) {
	for _, c := range []struct {
		args []string
		want bool
	}{
		{[]string{"/opt/bin/codex", "resume", "x"}, true},
		{[]string{"codex", "app-server", "--listen", "unix://"}, false},
		{[]string{"codex", "exec", "hi"}, false},
		{[]string{"node", "/usr/bin/codex"}, false},
		{[]string{""}, false},
	} {
		if got := isWindow(c.args); got != c.want {
			t.Errorf("isWindow(%q) = %v", c.args, got)
		}
	}
}

func TestClosedWindowsLeaveTheList(t *testing.T) {
	tui := func(id, dir string, st session.State) entry {
		return entry{thread{ID: id, Cwd: dir, Originator: "codex-tui"}, session.Session{ID: id, State: st}}
	}
	ide := tui("ide", "/a", session.Finished)
	ide.thread.Originator = "codex_vscode"
	list := []entry{
		tui("open", "/open", session.Finished), tui("closed", "/a", session.Finished),
		tui("still asks", "/a", session.NeedsYou), tui("still works", "/a", session.Working), ide,
	}
	ids := func(open map[string][]int) (out []string) {
		for _, s := range dropClosed(list, open) {
			out = append(out, s.ID)
		}
		return out
	}
	if got := ids(map[string][]int{"/open": {1}}); !slices.Equal(got, []string{"open", "still asks", "still works", "ide"}) {
		t.Errorf("got %q", got)
	}
	// A window in an unknown folder may show any of them, so all stay.
	if got := ids(map[string][]int{"/open": {1}, "/elsewhere": {2}}); len(got) != len(list) {
		t.Errorf("got %q", got)
	}
}
