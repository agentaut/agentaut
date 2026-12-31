# 1. Terminal screen

Status: accepted, 31 December 2026. "Opening a session" is replaced by [2. Agents run inside](0002-agents-run-inside.md)

## Goal

One screen that shows every open Claude Code and Codex session and which one needs you. Done when two Claude Code and two Codex sessions are open and all four show the right state.

## Approaches

| Approach | For | Against |
|---|---|---|
| **One Go program (chosen)** | One small file to install, starts at once, strong terminal libraries | A later phone plugin will be in another language |
| TypeScript program | Same language as the phone plugin | Needs Node or Bun on every machine |
| Background hub plus a client | Ready for Waybar and phone | Two programs to run before anything needs it |

The hub comes in step 2, when Waybar becomes the second reader. `agentaut --json` covers scripts until then.

## Where the data comes from

| Tool | Source | Changes your settings? |
|---|---|---|
| Claude Code | `claude agents --json --all`, plus the end of the session's transcript for the question and last message | No |
| Codex | The background service that Codex windows share, over its local socket | No |

Agentaut only reads. It never starts the Codex service, answers a prompt or opens a login file.

## States

| Shown | Claude Code | Codex |
|---|---|---|
| Needs you | `waiting`, `blocked` | `active` with a `waitingOn…` flag |
| Working | `busy`, `working` | `active` |
| Finished | `idle` after a reply, `done`, `stopped` | `idle` after a turn |
| Failed | `failed`, or `idle` after an API error | `systemError`, or a failed last turn |
| Ready | `idle` with no reply yet | no turns yet |

## Opening a session

`Enter` focuses the window that already runs the session, so a session never gets two writers. A background Claude Code session has no window, so it opens inside Agentaut with `claude attach`.

## Known limits

- A Codex window started with `--no-daemon` does not join the shared service, so it is not listed.
- Codex reports that it is waiting for approval but not the exact command. Open the window to read it.
- Window jumping supports Hyprland and tmux.
- Codex keeps a closed session loaded for a while. Agentaut hides it once it is over, unless a Codex window runs in the same folder.

## Safety

Session text comes from models and web pages. All of it is stripped of terminal control codes before it is drawn.
