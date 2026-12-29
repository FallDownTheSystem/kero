---
title: Coding Agents
description: Teach Claude Code, Codex and other agents to run work beside themselves and report their progress in Kero.
---

# Coding Agents

Agents running in Kero can use the `kero` command like you do: start a dev server in a pane below them, hand a review to a second agent, wait for tests, and tell you when they're blocked.

## Install the skill

```sh
kero skill setup
```

This installs two things:

- A **skill** that teaches agents the CLI. Claude Code reads it from `~/.claude/skills/kero`, CodeBuddy Code from `~/.codebuddy/skills/kero`, Antigravity CLI (`agy`) from `~/.gemini/config/skills/kero`, and Codex, OpenCode and other agents from `~/.agents/skills/kero`. Its `SKILL.md` is short: a list of the reference files beside it, in `reference/`, each with when to read it, such as `orchestrating.md` before starting child sessions, `reporting.md` before reporting to an orchestrator, and `worktrees-prs.md` before a handoff or a merge. Agents read only the ones a task needs.
- A **hook** that runs as an agent starts a session. It tells the agent which Kero session and pane it's in, so it doesn't spend time finding out, and has it name an unnamed session after its task, such as `fix-login-redirect`, so you don't have to. It also tells Kero the agent's own session, so that after kerod restarts, as after a reboot, the agent [picks up its conversation](./sessions.md#kerod). The same hook runs as the agent ends each turn, and tells Kero the turn's end and its reply, so that an [orchestrator](./orchestrators.md) hears of a child's turn when it ends, not when its screen looks idle. It prints nothing there, and runs in the background, so it never holds the agent up.

The hook goes where each agent looks for one, for the agents you have installed:

| Agent          | Where the hook goes                                                                                         |
| -------------- | ----------------------------------------------------------------------------------------------------------- |
| Claude Code    | `SessionStart`, `Stop`, `StopFailure`, `UserPromptSubmit`, and `PreToolUse`, `PostToolUse` and `PostToolUseFailure` of `Bash` hooks in `~/.claude/settings.json`, and Kero's plugin `kero@kero` |
| CodeBuddy Code | A `SessionStart` hook in `~/.codebuddy/settings.json`                                                       |
| Codex          | `SessionStart`, `Stop`, `Interrupt`, and `PreToolUse` and `PostToolUse` of `Bash` hooks in `~/.codex/hooks.json` |
| Pi             | An extension, `~/.pi/agent/extensions/kero.ts`                                                              |
| OMP            | An extension, `~/.omp/agent/extensions/kero.ts`                                                             |
| PiG            | An extension, `~/.pig/agent/extensions/kero.ts`                                                             |
| OpenCode       | A plugin, `~/.config/opencode/plugins/kero`                                                                 |
| Antigravity CLI | A hook named `kero` in `~/.gemini/config/hooks.json`, of `SessionStart`, `PreInvocation`, `Stop`, and `PreToolUse` and `PostToolUse` of `run_command` |

Claude Code's plugin lives in Kero's own folder, as a plugin marketplace named `kero`, which setup adds and installs from with Claude Code's `claude plugin` commands. Claude Code reads it from there as each session starts, so it follows Kero as it updates.

Kero follows `CLAUDE_CONFIG_DIR`, `CODEBUDDY_CONFIG_DIR`, `CODEX_HOME`, `PI_CODING_AGENT_DIR`, `PI_CONFIG_DIR`, `PIG_CODING_AGENT_DIR`, `PIG_HOME` and `XDG_CONFIG_HOME` when they move an agent's files, and leaves the rest of each settings file as it was.

Pass `--agent` with `claude`, `codebuddy`, `codex`, `pi`, `omp`, `pig`, `opencode` or `agy` to set up one agent only. Setup is once: each of the skill's files is a link to Kero's own copy (a copy, on Windows without Developer Mode), which follows Kero as it updates, gaining the files a newer skill adds and losing those it drops, while files of your own in the skill's folder stay, and Kero keeps the Pi, OMP, PiG and OpenCode plugins current too. `kero skill status` tells you whether each part is current. A Claude Code or Codex hook that an older Kero put in shows as outdated, as it has no turn-end or [build](#builds-and-tests) hooks yet: run `kero skill setup` again to add them, or **Update** in **Settings › Agents**.

```sh
kero skill status    # what's installed, and whether it's current
kero skill show      # print SKILL.md; kero skill show reporting prints reference/reporting.md
kero skill remove    # uninstall the skill and the hooks, leaving your own files
```

The hook works only in agent sessions started after setup, and agents may ask first:

- **Claude Code** runs hooks only in folders you trust.
- **Codex** asks you to approve a new hook: approve Kero's with `/hooks`.
- **OpenCode** loads plugins as its background service starts: run `opencode service restart` once, when no session is busy.

OpenCode runs an agent's commands in its background service rather than in the pane, so they don't have `KERO_SESSION` and `KERO_PANE`. Kero tells the agent its pane instead, for it to name as the target. For the same reason, `kero report` from an OpenCode agent doesn't reach its pane.

Antigravity CLI runs its hooks with the first prompt of a conversation, not as it starts: until then, Kero doesn't know which conversation the pane has. It waits for its hooks, which take a moment at the start and the end of a turn.

Outside Kero, the hook does nothing.

## How agents get Kero's messages

Kero sends agents messages: an [orchestrator's](./orchestrators.md) reports of its children, [PR watch](./pull-requests.md), a page's answers and **Send to Session…**. Each goes once the agent is at its prompt, through the agent's own way in, so that it never touches what you are typing in the prompt:

| Agent       | How the message comes                                                         |
| ----------- | ----------------------------------------------------------------------------- |
| Claude Code | Kero's plugin runs `kero inbox` for the whole session, and Claude gets each message from it as an event. A long message comes as its start, and a file in Kero's folder holds it whole for Claude to read. |
| Codex       | `codex queue`, which Codex runs as a turn of its own. After you stop a turn, Codex holds it until your next prompt. |
| OpenCode    | OpenCode's background service, as a prompt queued after the turn.              |
| Pi, OMP     | Kero's extension, as a prompt of its own, or a follow-up of the turn it is in. |
| Antigravity CLI | Kero's `Stop` hook, as its turn ends, and it goes on with the message. At its prompt already, it has no way in: the message is typed. |

What you send yourself, a page's answers, **Send to Session…** and a review's **Send to Agent**, never reaches Claude Code as an event: Claude rightly takes an event for none of your words, and would not act on your answer. It is typed into Claude's prompt instead, as yours, and so it is for Antigravity CLI, whose hook's messages aren't yours either.

Claude Code is at its prompt as soon as its turn ends, even while subagents or shell commands it sent to the background still run: you can type to it then, and so can Kero. Its status stays **working** in the sidebar and for `kero wait`, as the agent still works and takes up their results in a turn of its own. Kero tells by Claude Code's `Stop` hook when the turn ends, and by its `UserPromptSubmit` hook, or the Enter that sends a prompt, when the next one starts. With hooks of a Kero that had no `Stop` hook yet, its messages wait until the background work is done, until you run `kero skill setup` again.

Other agents, and an agent whose way in fails, as one started before setup, get the message typed into their prompt and Enter pressed. Once you type in the pane after it, Kero presses no more Enters, so that your own text isn't sent.

An agent sends another session's agent a message the same way with `kero message <session> "<text>"` (`-` reads it from stdin): the agent reads whom it is from, as "your orchestrator, session …", so it doesn't take it for your words, as it would `kero prompt`'s. `kero prompt` and `kero key` stay for answering a question or permission the agent asks in its prompt, which Kero's messages wait out.

To see why a message was typed in: `kero status --json` shows `"inbox": true` on an agent's pane while Kero's listener takes its messages, and `kerod.log` has a line for each message: when it waits, and why (the agent works, or waits on a permission), how it reached the agent, and, for one typed in, the reason: no listener, your own words, or the agent's way in failed; or why it never will, as its pane closed. A pane's closing is there too, with who closed it: you in the app, `kero close` and the pane it ran in, or the pane's program as it exited. Just after kerod starts, a message for Claude Code, Pi or OMP waits up to 15 seconds for its listener to come back before it's typed. On Windows, Codex installed with npm takes messages through the `codex.exe` its package ships, as `codex.cmd` can't carry them; a Codex way in that fails is tried again after five minutes.

## What agents can do

Run something beside themselves:

```sh
kero split --down -- npm run dev
kero new -n review -- claude
```

Drive it and read the result:

```sh
kero prompt review "review the changes in src/auth"
kero wait tests --for idle,error --timeout 10m
kero read tests -n 60
```

Run tests beside themselves and read what failed:

```sh
pane=$(kero split --down -- go test ./...)
kero wait "$pane" --exit || kero read "$pane" -n 80
```

See the repository's worktrees, with what `git worktree list` doesn't tell: the sessions in each, which Kero made, what removing one would lose and what the automatic cleanup will do with it; check their own session's worktree, setup and pull request; and move their own session, with its conversation, into a git worktree, new or there already, or back to the main checkout, to go on there once their turn ends ([more](./worktrees.md#moving-a-session-into-a-worktree)):

```sh
kero worktree list
kero worktree status
kero worktree handoff fix-login --prompt "go on with the fix"
kero worktree handoff --main
```

Work with pull requests: write a [review guide](./pull-requests.md#review-guides), see the session's linked pull request, which Kero watches for them, typing a message starting "Kero PR watch:" into their prompt when its checks fail, and merge, update or check one out when you ask them to ([all of it](./cli.md)):

```sh
kero pr guide stop src/queue.go:10-42 --title "The new queue" "Why it exists."
kero pr status                  # the linked pull request: checks, conflicts
kero pr update-branch --rebase
kero pr stack update             # a stack: each branch back on the one below
kero pr merge --squash          # only when you ask: a merge can't be undone
kero pr checkout 123 --worktree -- claude
```

Tell you what's going on:

```sh
kero report working "Migrating the database" --progress 40
kero report blocked "Approve the production deploy?"
kero report done "Deployed to staging"
```

A `blocked` report turns the session to *waiting* and notifies you, so agents should use it only when they can't continue without you. The skill asks agents to keep the line current, in seven words or fewer: what they work on now, the result they reached ("Fixed login redirect loop", not "Done"), or the question they wait on.

## Builds and tests

Several agents that build or run tests at the same time can slow the whole machine down, whatever the number of sessions. So Kero lets only `heavy-slots` builds and test runs (2 by default, **Settings › Agents › Builds and tests**) run at once, over all sessions:

- **Claude Code, Codex and Antigravity CLI** need nothing more: Kero's `PreToolUse` hook holds a shell command that builds or tests, such as `go test`, `npm run build`, `cargo check`, `pytest` or `make`, before it starts, until a slot is free, and its `PostToolUse` hook gives the slot back as it ends. The wait comes before the command, so it counts against neither the agent's command timeout nor the tests' own. While it waits, the session's row in the sidebar says *Waiting for a build slot*, with its place in line, and the agent is told how long it waited.
- **Other agents and scripts** wrap the command: `kero lock heavy -- go test ./...`. It holds a slot while the command runs, gives it back as it exits, however it exits, and runs a `kero lock heavy` inside it at once.

Nothing waits for ever, and nothing fails for a slot: a command waits up to 9 minutes (or `kero lock heavy --timeout`) and then runs anyway. A slot comes back once its command ends, the agent's turn ends, the pane closes, or after 30 minutes, for a build sent to the background. Dev servers and watchers (`npm run dev`, `--watch`, `go run`) never count. Add your own commands with `heavy-command`, or take one out with a `!`. `heavy-slots = 0` turns it off.

On Windows, Kero also runs agents, and everything they start, below normal priority (`lower-agent-priority`), so that your desktop and Kero stay quick while they build. Work inside WSL or Docker runs outside it.

## Agents that run other agents

- An [orchestrator](./orchestrators.md) is an agent session that plans the work, starts child sessions for it and follows them, while you talk to it alone.
- [Ama](./ama.md) is Kero's helper agent, which starts and manages your sessions, worktrees, projects and settings for you, and answers questions about Kero.

## Remote Control

With **Remote Control** on (the default, in **Settings › Agents**), agents can also drive the app itself: show a session with `kero focus`, run menu actions with `kero do`, drive browser panes with `kero browser`, and start pull request reviews with `kero pr review`. Turn it off with `remote-control = false` to keep agents to their own sessions. [Ama](./ama.md#without-remote-control) doesn't need it.

## Environment

Every pane gets:

| Variable       | Value                          |
| -------------- | ------------------------------ |
| `KERO_SESSION` | The id of the pane's session   |
| `KERO_PANE`    | The id of the pane             |
| `KERO_SOCKET`  | Where kerod listens, for `kero` to reach it |
| `TERM`, `COLORTERM` | `xterm-256color` and `truecolor` |
| `TERM_PROGRAM`, `TERM_PROGRAM_VERSION` | `ghostty` and Ghostty's version, as Kero's terminal is Ghostty's, so programs that know Ghostty's keys and notifications use them |
| `LC_TERMINAL`, `LC_TERMINAL_VERSION` | `kero`, and its protocol's version |
| `SHELL`        | The pane's shell; on Windows, only when it is a POSIX shell, as bash |
| `LANG`         | `en_US.UTF-8`, when kerod had none of `LANG`, `LC_ALL` and `LC_CTYPE` |
| `PATH`         | kerod's, with Kero's own `bin` folder, which has `kero`, at its end |

The `env` setting's variables come after these, and win. A pane gets the rest of the environment kerod started with, the app's, but for what belongs to another terminal or agent, such as `TMUX`, `VSCODE_*`, `GHOSTTY_*`, `CLAUDECODE` and `CLAUDE_CODE_*`. So start Kero from a shell without `NO_COLOR` in it, or every pane loses its colors ([Troubleshooting](./troubleshooting.md#panes-without-colors)). [Ama's](./ama.md) panes also get `KERO_AMA`, and a worktree's [setup script](./worktrees.md#setup-scripts) gets `KERO_WORKTREE_PATH`, `KERO_PROJECT_ROOT` and `KERO_WORKTREE_BRANCH`.

Check `$KERO_PANE` to tell whether a script runs inside Kero.
