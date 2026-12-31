// Package session defines the one shape every agent session is turned into.
package session

import (
	"cmp"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/charmbracelet/x/ansi"
)

// State says what a session is doing. The order is the order on screen.
type State int

const (
	NeedsYou State = iota
	Working
	Finished
	Failed
	Ready
)

// States lists every state in display order.
var States = []State{NeedsYou, Working, Finished, Failed, Ready}

func (s State) String() string {
	return [...]string{"needs you", "working", "finished", "failed", "ready"}[s]
}

func (s State) MarshalJSON() ([]byte, error) {
	return json.Marshal(strings.ReplaceAll(s.String(), " ", "_"))
}

// Tool is the program that runs a session.
type Tool string

const (
	Claude      Tool = "claude"
	Codex       Tool = "codex"
	OpenCode    Tool = "opencode"
	Antigravity Tool = "agy"
	Gemini      Tool = "gemini"
	Shell       Tool = "shell"
)

// Ask is what a session is waiting for.
type Ask struct {
	Text    string   `json:"text"`
	Options []string `json:"options,omitempty"`
}

// Session is one agent session, whichever tool runs it.
type Session struct {
	ID          string    `json:"id"`
	Tool        Tool      `json:"tool"`
	Title       string    `json:"title"`
	Dir         string    `json:"dir"`
	State       State     `json:"state"`
	Activity    string    `json:"activity,omitempty"`
	Ask         *Ask      `json:"ask,omitempty"`
	LastPrompt  string    `json:"last_prompt,omitempty"`
	LastMessage string    `json:"last_message,omitempty"`
	Started     time.Time `json:"started,omitzero"`
	Since       time.Time `json:"since,omitzero"` // when the current state began

	PID   int    `json:"pid,omitempty"`
	JobID string `json:"job_id,omitempty"` // set for Claude Code background sessions
	Host  string `json:"host,omitempty"`   // set for sessions that run inside Agentaut
	Ended bool   `json:"ended,omitempty"`  // hosted, and only the last screen is left
}

// Key identifies a session across tools. A session that runs here keeps its
// key even when the tool in it moves on to another conversation.
func (s Session) Key() string {
	if s.Host != "" {
		return "host:" + s.Host
	}
	return string(s.Tool) + ":" + s.ID
}

// Merge joins what is known about the same session: that it runs here, and what
// its tool says about it.
func Merge(list []Session) []Session {
	var hosted, out []Session
	for _, s := range list {
		if s.Host != "" {
			hosted = append(hosted, s)
		}
	}
	used := map[string]bool{}
	for _, s := range list {
		if s.Host != "" {
			continue
		}
		for _, h := range hosted {
			if !used[h.Host] && same(s, h) {
				used[h.Host] = true
				s.Host, s.PID = h.Host, h.PID
				if h.Ended {
					s.Ended, s.State, s.Activity = true, h.State, h.Activity
				}
				break
			}
		}
		out = append(out, s)
	}
	for _, h := range hosted {
		if !used[h.Host] {
			out = append(out, h)
		}
	}
	return out
}

func same(s, h Session) bool {
	if s.Tool != h.Tool {
		return false
	}
	if s.ID == h.ID || s.PID != 0 && s.PID == h.PID {
		return true
	}
	// These do not say which process shows a session. The window title does.
	title := strings.TrimRight(h.Title, "….")
	return (s.Tool == Codex || s.Tool == OpenCode) && s.PID == 0 && s.Dir == h.Dir && title != "" && strings.HasPrefix(s.Title, title)
}

// Sort orders sessions by state, then most recent change first.
func Sort(list []Session) {
	slices.SortStableFunc(list, func(a, b Session) int {
		return cmp.Or(cmp.Compare(a.State, b.State), b.Since.Compare(a.Since), cmp.Compare(a.Key(), b.Key()))
	})
}

// Clean removes terminal control codes, so session text cannot move the
// cursor, recolour the screen or write to the clipboard. Newlines are kept.
func Clean(s string) string {
	s = strings.ReplaceAll(ansi.Strip(s), "\t", "  ")
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if r != '\n' && (unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r)) {
			return -1
		}
		return r
	}, s))
}

// Line is Clean on a single line.
func Line(s string) string { return strings.Join(strings.Fields(Clean(s)), " ") }

// ShortDir replaces the home folder with ~.
func ShortDir(dir string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return dir
	}
	if rel, err := filepath.Rel(home, dir); err == nil && rel != ".." && !strings.HasPrefix(rel, "../") {
		return filepath.Join("~", rel)
	}
	return dir
}
