package ui

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"github.com/agentaut/agentaut/internal/session"
)

// Demo is a Source with example sessions, for screenshots and first looks.
type Demo struct{}

func (Demo) List(context.Context) ([]session.Session, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	now := time.Now()
	ago := func(m int) time.Time { return now.Add(-time.Duration(m) * time.Minute) }
	dir := func(name string) string { return filepath.Join(home, "code", name) }
	return []session.Session{
		{
			ID: "1", Tool: session.Claude, Title: "Add tests for the shop API", Dir: dir("shop-api"), State: session.NeedsYou,
			Activity: "Which database should the tests use?", Started: ago(18), Since: ago(2),
			Ask:         &session.Ask{Text: "Which database should the tests use?", Options: []string{"SQLite in memory", "Postgres in Docker"}},
			LastPrompt:  "Write tests for every API route",
			LastMessage: "The API routes are done. I need one choice before I write the tests.",
		},
		{
			ID: "2", Tool: session.Codex, Title: "Update the payment library", Dir: dir("shop-web"), State: session.NeedsYou,
			Activity: "Waiting for your approval", Started: ago(9), Since: ago(4),
			Ask:         &session.Ask{Text: "Waiting for your approval"},
			LastPrompt:  "Move to the newest payment library and fix what breaks",
			LastMessage: "I'll install the new version first, then run the type checker.",
		},
		{
			ID: "3", Tool: session.Claude, Title: "Build the contact form", Dir: dir("portfolio"), State: session.Working,
			Activity: "Editing contact-form.tsx", Started: ago(31), Since: ago(6),
			LastPrompt:  "Add a contact form with validation",
			LastMessage: "The layout is in place. Adding validation to each field now.",
		},
		{
			ID: "4", Tool: session.Codex, Title: "Track prices every hour", Dir: dir("price-tracker"), State: session.Working,
			Activity: "Running go test ./...", Started: ago(52), Since: ago(14),
			LastPrompt: "Check prices every hour and store the history",
		},
		{
			ID: "5", Tool: session.Codex, Title: "Rewrite the install guide", Dir: dir("docs"), State: session.Finished,
			Activity: "Rewrote the install section and checked every link.", Started: ago(40), Since: ago(21),
			LastPrompt:  "Make the install guide shorter",
			LastMessage: "Rewrote the install section and checked every link.",
		},
		{
			ID: "6", Tool: session.Claude, Title: "Nightly dependency check", Dir: dir("shop-api"), State: session.Failed,
			Activity: "API Error: the connection was lost", Started: ago(75), Since: ago(70),
			LastPrompt: "Check for outdated packages",
		},
	}, nil
}
