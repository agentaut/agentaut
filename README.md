<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/banner-dark.png">
    <img src="docs/assets/banner-light.png" alt="Agentaut: all your agents, one terminal" width="640">
  </picture>
</p>

<p align="center">
  <a href="https://github.com/agentaut/agentaut/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/agentaut/agentaut/ci.yml?branch=main&style=flat-square&label=tests" alt="Tests"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-ff4f9a?style=flat-square" alt="License: MIT"></a>
  <img src="https://img.shields.io/badge/status-early%20development-141414?style=flat-square" alt="Status: early development">
  <img src="https://img.shields.io/badge/platform-Linux%20first-141414?style=flat-square" alt="Platform: Linux first">
</p>

Run all your coding agents in one terminal. See which one needs you, and answer it right there.

[Install](#install) · [Use](#use) · [How it works](#how-it-works) · [Roadmap](#roadmap)

![Agentaut with a list of sessions on the left and a live agent session on the right](docs/assets/screenshot.png)

When you run several coding agents, each one lives in its own terminal. One stops to ask a question, and you find out twenty minutes later. Agentaut keeps them all in one screen: the list on the left, the selected agent's real terminal on the right. You type, approve and code there.

- **It finds your agents.** Claude Code, Codex, OpenCode, Antigravity and Gemini CLI are picked up if they are installed. A plain terminal works too.
- **Nothing stops when you close it.** Your agents keep working and are there when you open Agentaut again.
- **It brings in what is already open.** Claude Code, Codex and OpenCode sessions from other windows are in the list. Press `Enter` to continue one here.
- **No setup.** No hooks, no accounts and no changes to your agents' settings.

## Install

You need Linux, [tmux](https://github.com/tmux/tmux/wiki/Installing) 3.5 or newer and [Go](https://go.dev/dl/) 1.27 or newer.

```bash
go install github.com/agentaut/agentaut@latest
```

Go puts the program in `~/go/bin`. If your shell cannot find `agentaut`, add that folder to your `PATH`.

## Use

```bash
agentaut
```

Press `n`, choose an agent and a folder, and start typing.

| Key | What it does |
|---|---|
| `n` | Start a session |
| `r` | Continue an earlier session |
| `↑` `↓` | Move through the list |
| `Enter` | Type in the selected session, or bring it here from another window |
| `Ctrl+]` | Go back to the list |
| `Tab` | Go to the next session that needs you |
| `x` | End the selected session |
| `/` | Search by name, folder, agent or state |
| `?` | Show all keys |
| `q` | Close Agentaut. The sessions keep working |

While you type in a session, every key except `Ctrl+]` goes to the agent. The mouse works too: click a session to select it, click the agent to type, scroll to read back.

`agentaut --json` prints the sessions once, for scripts and status bars. The output includes your prompts and the agents' messages, so treat it as private.

## Sessions from other windows

| Agent | What `Enter` does |
|---|---|
| Claude Code, idle | Asks you first, then closes it in the other window and continues it here. Unsent text and commands still running there are lost |
| Claude Code, busy | Nothing. Let it finish, or type `/bg` in its window and then press `Enter` here |
| Claude Code, in the background | Opens it here |
| Codex, OpenCode | Opens the same live session here. Both windows show it |
| Antigravity, Gemini CLI | Not listed. Close it there and use `r` here |

## How it works

Sessions run in a private tmux server, separate from your own tmux and its settings. Agentaut draws the selected one inside its screen. The state of a session comes from `claude agents --json` and the transcript for Claude Code, from the local services that Codex and OpenCode windows share, and from the window title for the others. The [design notes](docs/design) have the details.

**Known limits**

- For Antigravity, the list shows working or ready, but not yet that it needs you.
- OpenCode needs version 2. Its state can be up to five seconds old.
- A Codex window started with `--no-daemon` is not listed.
- Google ended Gemini CLI for personal accounts in June 2026. It still works with a paid API key.

## Roadmap

1. All agents in one terminal (ready)
2. Waybar counter and desktop notifications
3. Android phone
4. Automations: timers, GitHub Actions, Zapier
5. Cloud sessions
6. Voice calls through a Bluetooth watch

## Principles

- **Local first.** It runs on your own machine.
- **Your logins stay yours.** Agentaut runs the official programs as they are and never reads your login tokens.
- **Nothing is approved for you.** If you do not answer, the agent's own prompt stays open.

## Contributing

Read the [contributing guide](https://github.com/agentaut/.github/blob/main/CONTRIBUTING.md) and the [security policy](https://github.com/agentaut/.github/blob/main/SECURITY.md).

## License

[MIT](LICENSE)

<sub>Independent project, not affiliated with or endorsed by Anthropic, OpenAI, Google or OpenCode. Product names belong to their owners.</sub>
