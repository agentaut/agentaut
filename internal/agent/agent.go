// Package agent knows the coding agents Agentaut can run.
package agent

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"time"
	"uuid"

	"github.com/agentaut/agentaut/internal/session"
)

// Status says whether an agent can be used right away.
type Status int

const (
	Unknown Status = iota // the agent has no way to ask, or the check failed
	Ready
	NeedsLogin
)

// Agent is a program that can run in a session.
type Agent struct {
	Tool session.Tool
	Name string
	Note string // something to know before choosing it

	command string
	args    func(id string) []string // for tools that accept a session id
	check   []string                 // exits with 0 when signed in, 1 when not
	earlier []string                 // continues an earlier session, or asks which one
}

var known = []Agent{
	{Tool: session.Claude, Name: "Claude Code", command: "claude", check: []string{"auth", "status"}, earlier: []string{"--resume"},
		args: func(id string) []string { return []string{"--session-id", id} }},
	{Tool: session.Codex, Name: "Codex", command: "codex", check: []string{"login", "status"}, earlier: []string{"resume"}},
	{Tool: session.OpenCode, Name: "OpenCode", command: "opencode", earlier: []string{"--continue"}},
	{Tool: session.Antigravity, Name: "Antigravity", command: "agy", check: []string{"models"}, earlier: []string{"--continue"}},
	{Tool: session.Gemini, Name: "Gemini CLI", command: "gemini", earlier: []string{"--resume"}, Note: "personal accounts moved to Antigravity"},
}

// Installed returns the agents found on this computer, and a plain shell.
func Installed() []Agent {
	var list []Agent
	for _, a := range known {
		if path, err := exec.LookPath(a.command); err == nil {
			a.command = path
			list = append(list, a)
		}
	}
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/sh"
	}
	return append(list, Agent{Tool: session.Shell, Name: "Terminal", command: shell})
}

// Check asks the agent whether the user is signed in. It never reads the files
// that hold the login.
func (a Agent) Check(ctx context.Context) Status {
	if a.Tool == session.Shell {
		return Ready
	}
	if a.check == nil {
		return Unknown
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	err := exec.CommandContext(ctx, a.command, a.check...).Run()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return Ready
	case errors.As(err, &exit) && exit.ExitCode() == 1:
		return NeedsLogin
	}
	return Unknown
}

// New returns the command for a new session and, if it can be chosen, its id.
func (a Agent) New() (id string, command []string) {
	if a.args == nil {
		return "", []string{a.command}
	}
	id = uuid.New().String()
	return id, append([]string{a.command}, a.args(id)...)
}

// Earlier returns the command that continues an earlier session in a folder.
// It is nil for programs without sessions.
func (a Agent) Earlier() []string {
	if a.earlier == nil {
		return nil
	}
	return append([]string{a.command}, a.earlier...)
}
