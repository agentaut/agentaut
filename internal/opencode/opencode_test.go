package opencode

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/agentaut/agentaut/internal/proc"
	"github.com/agentaut/agentaut/internal/session"
)

// The shapes are what OpenCode 2.4.2 answers.
const sessions = `{"data":[
 {"id":"old","title":"From yesterday","outcome":"succeeded","time":{"created":1000,"updated":2000,"busy":1500,"idle":2000},"location":{"directory":"/shop"}},
 {"id":"done","title":"Add prices","outcome":"succeeded","time":{"created":100000,"updated":130000,"busy":110000,"idle":130000},"location":{"directory":"/shop"}},
 {"id":"asks","title":"Run tests","outcome":null,"time":{"created":100000,"updated":120000,"busy":120000},"location":{"directory":"/api"}},
 {"id":"question","title":"Pick a colour","time":{"created":100000,"updated":120000,"busy":120000,"idle":110000},"location":{"directory":"/web"}},
 {"id":"closed","title":"No window","outcome":"failed","time":{"created":100000,"updated":120000,"busy":110000,"idle":120000},"location":{"directory":"/gone"}}
],"cursor":{}}`

func source() *Source {
	s := New()
	at := time.UnixMilli(90000)
	s.windows = func() map[string][]proc.Process {
		return map[string][]proc.Process{"/shop": {{PID: 1, Started: at}, {PID: 2, Started: at}}, "/api": {{PID: 3, Started: at}}, "/web": {{PID: 4, Started: at}}}
	}
	s.get = func(_ context.Context, path string) ([]byte, error) {
		switch {
		case path == "/api/session":
			return []byte(sessions), nil
		case path == "/api/session/helper":
			return []byte(`{"data":{"id":"helper","parentID":"asks"}}`), nil
		case strings.HasPrefix(path, "/api/permission/request") && strings.HasSuffix(path, "=%2Fapi"):
			return []byte(`{"data":[{"id":"p","sessionID":"helper","action":"shell","resources":["go test ./..."]}]}`), nil
		case strings.HasPrefix(path, "/api/form") && strings.HasSuffix(path, "=%2Fweb"):
			return []byte(`{"data":[{"sessionID":"question","title":"Questions","fields":[{"title":"Colour","description":"Red or blue?","options":[{"label":"Red"},{"label":"Blue"}]}]}]}`), nil
		}
		return []byte(`{"data":[]}`), nil
	}
	return s
}

func TestListsOpenSessionsAndWhatTheyAsk(t *testing.T) {
	list, err := source().List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]session.Session{}
	for _, s := range list {
		got[s.ID] = s
	}
	if len(got) != 3 {
		t.Fatalf("got %d sessions: %v", len(got), list)
	}
	if s := got["done"]; s.State != session.Finished || s.PID != 0 {
		t.Errorf("done: %+v", s)
	}
	if s := got["asks"]; s.State != session.NeedsYou || s.PID != 3 || s.Ask == nil || s.Ask.Text != "Allow shell? go test ./..." {
		t.Errorf("asks: %+v", s)
	}
	if s := got["question"]; s.State != session.NeedsYou || s.Ask == nil || s.Ask.Text != "Red or blue?" || len(s.Ask.Options) != 2 {
		t.Errorf("question: %+v", s)
	}
}

func TestAnswersAreKept(t *testing.T) {
	s, calls := source(), 0
	get := s.get
	s.get = func(ctx context.Context, path string) ([]byte, error) {
		if path == "/api/session" {
			calls++
		}
		return get(ctx, path)
	}
	for range 3 {
		if list, err := s.List(context.Background()); err != nil || len(list) != 3 {
			t.Fatal(list, err)
		}
	}
	if calls != 1 {
		t.Errorf("asked %d times", calls)
	}
}

func TestAnErrorIsReported(t *testing.T) {
	s := source()
	s.get = func(context.Context, string) ([]byte, error) { return nil, errors.New("exit status 1") }
	if _, err := s.List(context.Background()); err == nil {
		t.Error("no error")
	}
}
