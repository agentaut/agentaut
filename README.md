<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/banner-dark.png">
    <img src="docs/assets/banner-light.png" alt="Agentaut: all your agents, one terminal" width="640">
  </picture>
</p>

<p align="center">
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-ff4f9a?style=flat-square" alt="License: MIT"></a>
  <img src="https://img.shields.io/badge/status-early%20development-141414?style=flat-square" alt="Status: early development">
  <img src="https://img.shields.io/badge/platform-Linux%20first-141414?style=flat-square" alt="Platform: Linux first">
</p>

Agentaut shows all your Claude Code and Codex sessions in one terminal screen and tells you which one needs you.

[The problem](#the-problem) · [First version](#first-version) · [Roadmap](#roadmap) · [Principles](#principles)

> **Status: early development.** There is nothing to install yet.

![Planned terminal screen with sessions grouped by needs you, working and finished](docs/assets/terminal-design.png)

<sub>Planned design with example data, not a screenshot of a working app.</sub>

## The problem

When you run several coding agents, each one lives in its own terminal. One stops to ask a question and waits, and you find out twenty minutes later. Claude Code and Codex can each list their own sessions, but neither shows the other's.

## First version

- Finds the Claude Code and Codex sessions on your computer
- Groups them by **needs you**, **working**, **finished** and **failed**
- Shows what the selected session is asking or doing
- Opens a session with one key

It is done when two Claude Code sessions and two Codex sessions are open and all four show the right status.

## Roadmap

1. Terminal screen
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
