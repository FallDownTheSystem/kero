---
title: Orchestrators
description: An agent session that plans the work, starts child sessions for it and follows them, while you talk to it alone.
---

# Orchestrators

An orchestrator is an agent session that plans the work, starts other sessions for it, its **children**, and follows them, while you talk to it alone.

## Starting one

Start one from the [New Session dialog](./sessions.md#new-session-dialog) with **Orchestrator** and an optional **Goal**, or:

```sh
kero new --orchestrator --goal "Ship the new login page"
kero new -p api --orchestrator --goal "Ship the new login page" -- codex   # another agent than default-agent
kero orchestrator <session>       # make a session one; kero orchestrator <session> off undoes it
```

`kero orchestrator <session> off` makes it an ordinary session again, whose children become top-level sessions.

## Its role prompt and agent

Its agent, the one chosen (else `default-agent`), starts on a role prompt: plan and delegate, to a subagent of its own or to a child it starts with `kero new`, whichever fits, one child for each piece that can ship alone; send a follow-up to the child that already holds the work, with `kero message`, rather than start another; give every child a brief of the same parts: your goal in your words, the decisions made, the files and links, what done looks like and how to check it, and the report to end with; have each child show you its decisions as a page in its own session and report when one waits, and tell you only which session waits rather than relay them; ship work of several parts through one integrator, only once every part has reported, after asking you for the exact action ("Merge the 3 PRs and tag v2.2.0?"); close children whose work is merged or has nothing to ship; answer what it can, ask you only what it must, reply to a report that needs nothing with a plain OK rather than a summary, answer you briefly, the result first and then the one decision it needs, and keep the goal in mind. The details are in the kero skill's `reference/orchestrating.md` (`kero skill show orchestrating`), which the prompt has it read before starting a child. Replace the prompt in **Settings › Agents › Orchestrators** (`orchestrator-prompt`), where `{goal}` is its goal and `{agent}` the default agent. To give orchestrators' agents arguments of their own, such as `--model opus`, whichever agent they run, set **Arguments** there (`orchestrator-agent-args`): Kero adds them after the agent's command when an orchestrator starts and when it resumes.

## Children, reports and the sidebar

- **Children.** A session an orchestrator starts with `kero new` is its child, in its project. There is one level: a child's own `kero new` starts another child of the same orchestrator, never a grandchild. `kero new --parent <session>` names the orchestrator, `--parent none` starts a session of none. `orchestrator-max-children` limits how many run at once. The orchestrator answers and instructs its children with `kero message <child> "<text>"`, which a child reads as its orchestrator's, and keeps `kero prompt` for a question or permission a child asks in its prompt.
- **Resuming a child.** A child's conversation resumed, with `kero resume`, from History, or as Kero restores sessions after a restart or a crash, is its orchestrator's child again, while that orchestrator is open and has room. `kero resume` run from an orchestrator, or one of its children, makes the resumed session its child, as `kero new` does, and takes `--parent <session|none>` too. `kero parent <session> [orchestrator|none]` makes a session that is already open a child, in its orchestrator's project, or a top-level session again.
- **Reports.** Kero sends the orchestrator a message, once it's at its prompt, through the agent's [own way in](./agents.md#how-agents-get-keros-messages), which leaves what you are typing alone, when a child comes to wait for input, goes idle after working, fails, exits or closes: one message for what comes close together, and nothing for a state that lasts under two seconds. A child sends its own result with `kero report --to-parent "<report>"` (or `-`, from stdin), which goes with the next report. The skill's `reference/reporting.md`, which Kero's hook points children to, asks for four parts: **Result**, with the evidence; **Not done**, with the assumptions you may want to undo; **Where**, the branch, commit, pull request or URL; and **Next**, the exact action and who takes it. A blocked child finishes all it can first, then starts its report with "Waiting on you:". Children also keep their sidebar line current with `kero report working|done|blocked`. A child its orchestrator closes itself isn't reported.
- **A child's turn.** When a child of Claude Code, Codex, Pi, OMP or Antigravity CLI ends its turn, its report carries the reply it ended the turn with, and says what it left running in the background, as "1 shell, 1 monitor still running". The agent's [hook](./agents.md) tells Kero the turn's end, its reply and its background work as the turn ends; without the hook, as for an interrupted turn or another agent, Kero tells the end from the child's screen and reads the reply from the agent's transcript. A turn that fails, as on an API error, is reported with its error. A long reply comes as its first and last thousand characters; `kero read <child> --reply` prints it whole. A turn with no new reply, as one that only compacted the conversation, isn't reported, nor is one the child already ended with `kero report --to-parent`, unless work still runs in the background. A report the child sends before it goes on working doesn't hide the reply it ends the turn with. Children are told that their last reply goes to the orchestrator, so they end a turn with their result or their question. A report waits until the orchestrator is at its prompt, and a child closed meanwhile takes its state lines with it: the orchestrator hears only that it closed, and still gets its summary.
- **The sidebar.** The orchestrator's row has its mark, and its goal in its tooltip; its children show right under it, each with a ↳, wherever they are moved. Its chevron folds them, which Kero remembers; folded, it counts the children that need you.
- **Notifications.** Children change the sidebar but don't notify you, nor count on the Dock's badge: the orchestrator hears of them. Its own waiting and errors notify as any session's. `notify-children` (**Settings › Notifications**) turns the children's back on.
- **You can still talk to a child**: click it and type. The orchestrator hears of it from the next report.
- **Closing** an orchestrator asks whether to close its children too or keep them as top-level sessions (`kero close <orchestrator> --children` closes them); a child in a worktree of its own keeps it, for the [cleanup](./worktrees.md#cleaning-up-worktrees). Closing a child takes it out of the tree, a worktree child asking about its worktree as any does.

`kero ls` marks orchestrators and children; `kero status <orchestrator>` shows its goal and children, and `kero status <child>` its orchestrator.
