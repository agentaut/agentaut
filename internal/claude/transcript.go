package claude

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/agentaut/agentaut/internal/session"
)

// tailSize is how much of a transcript is read. Titles and prompts are written
// again on every turn, so the end of the file holds everything shown.
const tailSize = 1 << 20

type toolUse struct {
	ID    string          `json:"id"`
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input"`
}

// transcript is what the end of a session file tells us.
type transcript struct {
	Title       string
	LastPrompt  string
	LastMessage string
	PromptAt    time.Time
	UpdatedAt   time.Time
	APIError    bool
	Pending     []toolUse // tools started but not finished, oldest first
}

type entry struct {
	Type        string    `json:"type"`
	Timestamp   time.Time `json:"timestamp"`
	Sidechain   bool      `json:"isSidechain"`
	Meta        bool      `json:"isMeta"`
	APIError    bool      `json:"isApiErrorMessage"`
	AITitle     string    `json:"aiTitle"`
	CustomTitle string    `json:"customTitle"`
	LastPrompt  string    `json:"lastPrompt"`
	Message     struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

type block struct {
	Type      string `json:"type"`
	Text      string `json:"text"`
	ToolUseID string `json:"tool_use_id"`
	toolUse
}

func readTranscript(path string) (transcript, error) {
	f, err := os.Open(path)
	if err != nil {
		return transcript{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return transcript{}, err
	}
	r := bufio.NewReader(f)
	if skip := info.Size() - tailSize; skip > 0 {
		if _, err := f.Seek(skip, io.SeekStart); err != nil {
			return transcript{}, err
		}
		r.Reset(f)
		_, _ = r.ReadBytes('\n') // the first line is cut in half
	}
	return parseTranscript(r)
}

func parseTranscript(r *bufio.Reader) (transcript, error) {
	var t transcript
	var aiTitle, customTitle string
	for {
		line, err := r.ReadBytes('\n')
		var e entry
		// A line that does not parse is still being written, or is a newer kind.
		if len(bytes.TrimSpace(line)) > 0 && json.Unmarshal(line, &e) == nil && !e.Sidechain {
			switch e.Type {
			case "ai-title":
				aiTitle = e.AITitle
			case "custom-title":
				customTitle = e.CustomTitle
			case "last-prompt":
				t.LastPrompt = e.LastPrompt
			case "user":
				t.user(e)
			case "assistant":
				t.assistant(e)
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return t, err
		}
	}
	t.Title = customTitle
	if t.Title == "" {
		t.Title = aiTitle
	}
	return t, nil
}

func (t *transcript) user(e entry) {
	t.UpdatedAt = e.Timestamp
	var blocks []block
	if json.Unmarshal(e.Message.Content, &blocks) == nil {
		result := false
		for _, b := range blocks {
			if b.Type == "tool_result" {
				result = true
				t.finish(b.ToolUseID)
			}
		}
		if result {
			return
		}
	}
	if !e.Meta {
		t.PromptAt, t.APIError, t.Pending = e.Timestamp, false, nil
	}
}

func (t *transcript) assistant(e entry) {
	t.UpdatedAt, t.APIError = e.Timestamp, e.APIError
	var blocks []block
	if json.Unmarshal(e.Message.Content, &blocks) != nil {
		return
	}
	for _, b := range blocks {
		switch {
		case b.Type == "text" && strings.TrimSpace(b.Text) != "":
			t.LastMessage = b.Text
		case b.Type == "tool_use":
			t.Pending = append(t.Pending, b.toolUse)
		}
	}
}

func (t *transcript) finish(id string) {
	for i, p := range t.Pending {
		if p.ID == id {
			t.Pending = append(t.Pending[:i], t.Pending[i+1:]...)
			return
		}
	}
}

// ask describes what the session is waiting for.
func (t transcript) ask(waitingFor string) *session.Ask {
	for i := len(t.Pending) - 1; i >= 0; i-- {
		p := t.Pending[i]
		if p.Name == "AskUserQuestion" {
			var in struct {
				Questions []struct {
					Question string `json:"question"`
					Options  []struct {
						Label string `json:"label"`
					} `json:"options"`
				} `json:"questions"`
			}
			if json.Unmarshal(p.Input, &in) == nil && len(in.Questions) > 0 {
				q := in.Questions[0]
				a := &session.Ask{Text: session.Line(q.Question)}
				for _, o := range q.Options {
					a.Options = append(a.Options, session.Line(o.Label))
				}
				return a
			}
		}
		if p.Name == "ExitPlanMode" {
			return &session.Ask{Text: "Approve the plan?"}
		}
	}
	if n := len(t.Pending); n > 0 && waitingFor != "input needed" {
		p := t.Pending[n-1]
		if d := p.detail(); d != "" {
			return &session.Ask{Text: "Allow " + p.label() + "? " + d}
		}
		return &session.Ask{Text: "Allow " + p.label() + "?"}
	}
	if waitingFor != "" {
		return &session.Ask{Text: "Waiting: " + session.Line(waitingFor)}
	}
	return &session.Ask{Text: "Waiting for your answer"}
}

func (t transcript) activity() string {
	if n := len(t.Pending); n > 0 {
		return t.Pending[n-1].activity()
	}
	return "Thinking"
}

type toolInput struct {
	Command     string `json:"command"`
	Description string `json:"description"`
	FilePath    string `json:"file_path"`
	Pattern     string `json:"pattern"`
	URL         string `json:"url"`
	Query       string `json:"query"`
}

func (u toolUse) input() (in toolInput) {
	_ = json.Unmarshal(u.Input, &in) // unknown shapes leave the fields empty
	return in
}

// label turns mcp__server__tool into "tool (server)".
func (u toolUse) label() string {
	if parts := strings.SplitN(u.Name, "__", 3); len(parts) == 3 && parts[0] == "mcp" {
		return session.Line(parts[2] + " (" + parts[1] + ")")
	}
	return session.Line(u.Name)
}

// detail is the exact thing the tool acts on, which is what you approve.
func (u toolUse) detail() string {
	in := u.input()
	for _, s := range []string{in.Command, in.FilePath, in.URL, in.Query, in.Pattern, in.Description} {
		if s != "" {
			return session.Line(s)
		}
	}
	return ""
}

func (u toolUse) activity() string {
	in := u.input()
	switch u.Name {
	case "Bash":
		if in.Description != "" {
			return session.Line(in.Description)
		}
		return "Running " + session.Line(in.Command)
	case "Edit", "Write", "MultiEdit", "NotebookEdit":
		return "Editing " + session.Line(filepath.Base(in.FilePath))
	case "Read":
		return "Reading " + session.Line(filepath.Base(in.FilePath))
	case "Grep", "Glob":
		return "Searching for " + session.Line(in.Pattern)
	case "WebSearch":
		return "Searching the web"
	case "WebFetch":
		return "Reading " + session.Line(in.URL)
	case "Agent", "Task":
		return "Agent: " + session.Line(in.Description)
	}
	return "Using " + u.label()
}
