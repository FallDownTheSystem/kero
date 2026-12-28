---
title: Sessions & Projects
description: How Kero groups terminal sessions by project and keeps them running in kerod.
---

# Sessions & Projects

Kero organizes your work in two levels: projects (folders) hold sessions (tasks), and every session keeps running in kerod until you close it.

## Sessions

A **session** is a unit of work: one task, one agent, one long-running process. It holds one or more [panes](./panes.md), each running a shell or a program.

| Action                     | Shortcut                                     |
| -------------------------- | -------------------------------------------- |
| New session                | <kbd>⌘</kbd> <kbd>T</kbd>                    |
| New session in home folder | <kbd>⌘</kbd> <kbd>⇧</kbd> <kbd>T</kbd>       |
| Go to session…             | <kbd>⌘</kbd> <kbd>P</kbd>                    |
| Resume a conversation…     | <kbd>⌘</kbd> <kbd>⇧</kbd> <kbd>O</kbd>       |
| Jump to session needing you | <kbd>⌘</kbd> <kbd>J</kbd>                   |
| Next / previous session    | <kbd>⌘</kbd> <kbd>⇧</kbd> <kbd>]</kbd> / <kbd>[</kbd> |
| Rename session             | <kbd>⌘</kbd> <kbd>R</kbd>                    |
| Close session              | <kbd>⌘</kbd> <kbd>⇧</kbd> <kbd>W</kbd>       |

Double-click the empty part of the sidebar to start a new session, as <kbd>⌘</kbd> <kbd>T</kbd> does.

Name sessions after their task, such as `fix-login-redirect` or `review-pr-42`, so you can find them in the sidebar and target them from the [CLI](./cli.md).

<a id="new-session-dialog"></a>

### The New Session dialog

The **+** beside a project's name in the sidebar, and **New Session** in the project's menu, open the New Session dialog. Choose what the session starts with the mouse or the arrow keys, and press <kbd>Return</kbd> (<kbd>Enter</kbd>) to start it:

- **Agent**, chosen as the dialog opens: a terminal with an agent already running in it, the one **Agent** below chooses. The agents are the commands of the `agent` setting, run in your shell so that your aliases and flags work, such as `cc` or `codex --full-auto`; `default-agent` is the one chosen as the dialog opens. Set them in **Settings › Agents**.
- **Terminal**: your shell.
- **New File**: an editor on a new file in the project's folder, `untitled.txt`, else `untitled-2.txt` and on, which its first save makes.
- **Browser**: a browser on a blank page.

For an agent or a terminal, **In a worktree** starts the session in a [git worktree of its own](./worktrees.md). **Branch** is the project folder's branch as the dialog opens: click it to pick another, the most recent first, or type a name no branch has to make that branch. Git checks a branch out in one worktree alone, and the project's folder has its own branch checked out already, so a branch checked out elsewhere asks where the session goes: **Open in that worktree**, or **New branch from** it, in a new worktree, under a name Kero suggests and you can change.

For an agent on a **New branch**, **Task** is what the agent starts on: Kero gives it to the agent as its first prompt and, while **Branch name** is empty, names the branch from it as you press **Start**, with the command that writes commit messages (**Settings › Git**), a quick run of Claude Code's or Codex's unless you set one. ✨ beside the name names it now, for you to change before starting. Type a name yourself and Kero uses yours. **Settings › Git › Worktree branch names** sets the prefix: the kind of the work, as `feat/` or `fix/`, which the model picks; a fixed one, as `kero/`; or none but what your own prompt asks for. A name a branch has already gets a number after it.

**Existing worktrees** lists the repository's other worktrees, the one used last first, with the sessions working in each. Click one to start the session there. Right-click one to remove it, or remove it with its branch: Kero first says what removing it would lose, as changed files or commits on no remote.

### Where a new session starts

The `new-session-directory` setting picks the folder:

- `current` (default): the directory of the session you're in
- `project`: the project's root folder
- `home`: your home folder
- a folder of yours, such as `new-session-directory = ~/Developer`, or **Custom…** in Settings › General. If the folder is gone, sessions start in your home. Sessions on other hosts start in their home.

### How an unnamed session is named

Until you or an agent name a session, the `session-name` setting (**Name sessions after** in Settings) picks what the sidebar shows:

- `focused` (default): the title of the program in the pane you're in. A pane running only its shell defers to the pane that needs you most.
- `lead`: the title of the program in the pane that needs you most, such as an agent that's working or waiting on you
- `folder`: the first pane's folder, whatever runs in it

Your [assistants'](./assistants.md) sessions belong to no project: they show in the sidebar's Assistants view, and the sessions they start show in their own projects, under the assistant there.

## Projects

A **project** is a folder. Kero groups sessions under their project in the sidebar. Open one with <kbd>⌘</kbd> <kbd>O</kbd>, drag folders from your file manager into the sidebar, or let `kero new` pick it by the directory a session starts in. Dropping folders opens one session per unique project; folders already registered reuse their project. Native folder drops always open on This Computer, even when a remote session is selected. Files and inaccessible folders are rejected. On macOS, file packages such as `.app` bundles are rejected too, matching the Open Project folder picker.

To change the order of projects, drag a project's header up or down in the sidebar, or use **Move** in its context menu: Move Up, Move Down, Move to Top or Move to Bottom. The order is kept across restarts.

```sh
kero projects            # list projects, in the sidebar's order
kero projects move my-app top   # move a project: top, bottom, up, down or a position (1 is the top)
kero new -p my-app       # start a session in a project by name
```

### Additional directories

A project can hold other repositories you work on from its own folder, such as a library and a service you change while working in the main repository, with its skills and `AGENTS.md`. **Add Directory…** in the project's context menu adds one, and **Remove Directory** takes it out again; `kero projects add-dir my-app ~/code/sdk` and `kero projects remove-dir my-app ~/code/sdk` do the same from a shell. Sessions keep starting in the project's own folder, but a session started in an additional directory joins the project, and the [Review tab](./pull-requests.md#the-review-tab) lists the additional directories' pull requests too.

### Inactive projects

When a project's last session closes, it stays in the active list. If it has no sessions for **more than seven days**, Kero moves it to **Inactive**, a sidebar section that is collapsed by default. For projects already empty when you first upgrade to a version with this feature, the seven days start at that upgrade.

Drag an empty project into **Inactive** to move it there sooner. To bring it back, expand **Inactive** and drag the project to **Active projects**. This starts a fresh seven-day period. Starting a session with the **+** beside an inactive project also returns it to the active list.

From a terminal, list candidates with `kero projects --json` (`canMarkInactive: true`). Move one with `kero projects inactive my-app`; undo with `kero projects active my-app`. You can also ask [Ama](./ama.md) to “clean up the sessions sidebar”: it proposes eligible empty projects and moves only the ones you mean. Cleanup never removes a project or closes a session.

## kerod

Sessions run in **kerod**, a daemon that the app starts on demand. Kero is a window onto kerod:

- Quitting Kero leaves every session running.
- Opening Kero again shows every session as it was, scrollback included.
- After kerod itself restarts, such as after a reboot, Kero starts your sessions again in their directories. Turn this off with `restore-sessions = false`.
- A pane that was running Claude Code, Codex, CodeBuddy Code, Pi, OMP, PiG, OpenCode or Antigravity CLI resumes its conversation, as the agent's own resume option would, once [Kero's skill](./agents.md#install-the-skill) is set up for that agent. Other programs don't start again unasked: their pane comes back at a shell. Turn this off with `resume-agents = false`.

```sh
kero daemon status       # is kerod running?
kero daemon restart      # restart it (sessions start again)
kero daemon stop         # stop it: the programs in the panes end
```

`kero daemon stop` and `restart` save the sessions first, as a reboot does: as kerod starts again, so do they, unless `restore-sessions` is off. To end every session for good, choose **Quit and End All Sessions…**, in the **Kero** menu (on Windows and Linux, in the sidebar's **Menus** button) or in the menu of Kero's icon in the notification area or menu bar; it asks first. See [Troubleshooting](./troubleshooting.md#restarting-kerod) for when to restart it.

## Past conversations

Kero remembers the conversations of Claude Code, Codex, CodeBuddy Code, Pi, OMP, PiG, OpenCode and Antigravity CLI that ran in its panes, once [Kero's skill](./agents.md#install-the-skill) is set up for the agent, so you can pick one up after its session is closed.

- <kbd>⌘</kbd> <kbd>P</kbd> lists the last few under **Recent Conversations**, and finds older ones as you type.
- **Session › Resume Conversation…** (<kbd>⌘</kbd> <kbd>⇧</kbd> <kbd>O</kbd>) lists them all.

Picking one starts a session in the directory and project it ran in, under the name its session had, and resumes it as the agent's own resume option would. A conversation a pane still runs takes you to that pane instead. Each conversation shows by its session's name, else by its title: Claude Code's own, or what the agent showed as the pane's title. To resume an agent's conversations with a launcher of your own, or with flags, set its command in Settings › Agents › **Resume commands**, as `cc --yolo --resume {session}`: it runs in your shell, so your shell's functions work too.

kerod keeps the last 200, in `conversations.json` beside its state, and each host keeps its own.

```sh
kero history             # the conversations, the last to run first
kero history login       # those matching "login"
kero resume 13b9         # resume one by its id, a prefix of it, or its name
```

<a id="ended-sessions"></a>

### In the sidebar

Turn on Settings › General › **Session history**, or `session-history = true`, to list them at the bottom of the sidebar too. **Ended** has the conversations no pane runs now, newest first: the five newest, then **Show all**. Those of your other hosts are among them, tagged with the host's name. Click its header to unfold it.

- Click one to resume it, as the palette does.
- Hover one and click the archive button to move it to **Archived**, below, where it can still be resumed. It leaves Archived when it runs again.
- Right-click one to resume, archive or restore it, copy its id or folder, show the folder, or delete it, which only Kero forgets. Right-click **Ended** to archive them all, or **Archived** to delete them all.

### Search

The **Search conversations** field at the foot of the sidebar finds conversations by what was said in them, as [fast-resume](https://github.com/angristan/fast-resume) does. It searches every conversation that Claude Code, Codex and Pi keep on each of your hosts, also those that never ran in Kero, and needs no skill. **Session › Search Conversations…** (<kbd>⌘</kbd> <kbd>⇧</kbd> <kbd>F</kbd>) goes to the field.

What it finds shows in place of the sessions, best first: a match in a title counts most, and newer conversations count more. Each shows its agent, folder, how many messages you wrote and when it last ran, then its title.

- Click one to show the messages that have your words, and **Resume** it. Double-click it to resume it at once.
- <kbd>↑</kbd> <kbd>↓</kbd> choose one, <kbd>Enter</kbd> resumes it, and <kbd>Esc</kbd> clears the search.
- Every word must be in the conversation. Quote a phrase, as `"login redirect"`, and leave out what has a word with `-word`.
- `agent:codex` or `agent:claude,pi` keeps those agents' conversations, `agent:!pi` or `-agent:pi` leaves one out. `dir:kero` keeps those in a folder whose path has `kero`.
- `date:today`, `date:yesterday`, `date:week` and `date:month` keep the newer ones; `date:<2d` those of the last two days, `date:>1w` those older than a week, in `m`, `h`, `d`, `w`, `mo` or `y`.

Conversations that a program ran, as `claude -p`, `codex exec` and subagents do, are left out. OpenCode keeps its conversations in a database that Kero doesn't read, so they aren't searched, nor are Antigravity CLI's, whose files don't tell their folder or whether a program ran them. kerod reads the agents' histories as a search first asks, and keeps what it read in `search.gob` beside its state, to read again only the histories that changed.
