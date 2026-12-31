# 2. Agents run inside

Status: accepted, 1 January 2027

## Goal

Everything happens in one terminal: start, prompt, answer and approve, without another window or tab. Done when a real agent can be started, used and left inside Agentaut, and still works after Agentaut was closed.

## Approaches

| Approach | For | Against |
|---|---|---|
| **Private tmux server, drawn by a terminal emulator in Agentaut (chosen)** | tmux already keeps programs alive through crashes and upgrades | Needs tmux. Two layers read the agent's output |
| Own background service that holds the terminals | No dependency, full control | We would rebuild what tmux does, including the redraw after opening again |
| Own chat screen on each agent's protocol | One look for all agents | Loses the agent's own features, and every update can break it |
| Whole screen for one session at a time | Simplest | The list is not visible while you work |

## How it works

- The server uses its own socket and its own settings file, so your tmux and `tmux.conf` are not touched.
- One tmux client runs in a hidden terminal. Its screen is kept by [cvt](https://github.com/charmbracelet/cvt) and drawn beside the list.
- The agent, its session id and its folder are stored with the tmux session. There is no other database.
- Programs are started without a shell, so names and folders cannot run commands.
- When Agentaut itself is started by Claude Code, the marks of that session are removed before the server starts.

## One session, one writer

Two programs that write to the same Claude Code session can lose messages. An idle session is therefore moved, never copied: ask the user, read the state again, end the other process, wait until it is gone, then resume. A busy session is left alone. Codex and OpenCode windows each share one service, so a second view is safe.

## OpenCode

Its service lists every session it ever had, not which window shows which one. Agentaut takes the latest sessions of a folder, as many as it has windows, if they were used since a window opened there. OpenCode counts a session that waits for approval as busy, so Agentaut also asks for open permissions and questions. It does that through the `opencode api` command, because the service's own password is not for other programs to read.

## Ctrl+]

What you type for an agent must never become a command for the list. Typing ends the search, so the session cannot leave the list. If the session itself ends, keys are ignored until you pause for a second.

Every other key belongs to the agent. `Ctrl+]` is the one key kept, because terminal programs rarely use it.

## Known limits

- An agent whose title does not show its state counts as working while it writes to the screen.
- What you copy in a session goes to your clipboard only if your terminal allows it (OSC 52).
