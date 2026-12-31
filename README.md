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

Agentaut shows all your Claude Code and Codex sessions in one terminal screen and tells you which one needs you.

[Install](#install) · [Use](#use) · [How it works](#how-it-works) · [Roadmap](#roadmap)

![Agentaut showing six sessions grouped by needs you, working, finished and failed, with details of the selected one](docs/assets/screenshot.png)

<sub>Real screen with example sessions. Run `agentaut --demo` to see it yourself.</sub>

When you run several coding agents, each one lives in its own terminal. One stops to ask a question, and you find out twenty minutes later. Claude Code and Codex can each list their own sessions, but neither shows the other's.

- **One list** for Claude Code and Codex, updated every second
- **The question itself**, with its options, or the exact command Claude wants to run
- **One key to the right window** on Hyprland, also inside tmux
- **No setup:** no hooks, no accounts, no changes to your Claude or Codex settings

## Install

You need Linux and [Go](https://go.dev/dl/) 1.27 or newer.

```bash
go install github.com/agentaut/agentaut@latest
```

Go puts the program in `~/go/bin`. If your shell cannot find `agentaut`, add that folder to your `PATH`.

## Use

```bash
agentaut
```

| Key | What it does |
|---|---|
| `↑` `↓` | Move through the list |
| `Enter` | Open the window of the selected session |
| `Tab` | Go to the next session that needs you |
| `/` | Search by name, folder, tool or state |
| `?` | Show all keys |
| `q` | Quit |

The mouse works too: click to select, click again to open.

`agentaut --json` prints the sessions once, for scripts and status bars. The output includes your prompts and the agents' messages, so treat it as private.

## How it works

Claude Code sessions come from `claude agents --json` and the session's own transcript. Codex sessions come from the background service that Codex windows share. Agentaut only reads: it never answers a prompt, starts a session or opens a login file. The [design note](docs/design/0001-terminal-screen.md) has the details.

**Known limits**

- Jumping to a window needs Hyprland for now. The list works in any terminal.
- A Codex window started with `--no-daemon` is not listed.
- For a Codex approval, open the window to read the exact command.

## Roadmap

1. Terminal screen (ready)
2. Waybar counter and desktop notifications
3. Approve, answer, prompt, start and stop from the list
4. Android phone
5. Automations: timers, GitHub Actions, Zapier
6. Cloud sessions
7. Voice calls through a Bluetooth watch

## Principles

- **Local first.** It runs on your own machine.
- **Your logins stay yours.** Agentaut uses the official command line tools and never reads your login tokens.
- **Nothing is approved for you.** If you do not answer, the agent's own prompt stays open.

## Contributing

Read the [contributing guide](https://github.com/agentaut/.github/blob/main/CONTRIBUTING.md) and the [security policy](https://github.com/agentaut/.github/blob/main/SECURITY.md).

## License

[MIT](LICENSE)

<sub>Independent project, not affiliated with or endorsed by Anthropic or OpenAI. Claude and Codex are names of their respective owners.</sub>
