---
title: Configuration
description: Kero's configuration file, its keys and their defaults.
---

# Configuration

Kero keeps its settings in one plain-text file. The Settings window (<kbd>⌘</kbd> <kbd>,</kbd>) edits it for you, keeping your comments and order, and Kero reloads it when you edit it by hand.

## The file

Kero reads, in order of preference:

1. `$KERO_CONFIG`
2. `$XDG_CONFIG_HOME/kero/config`
3. `~/.config/kero/config`

On Windows too, the file is `~/.config/kero/config`, as `C:\Users\<you>\.config\kero\config`; `kero config path` prints where it is. Beside it are `agents.toml`, [your own agents](./status.md#your-own-agents), and `ama`, [Ama's folder](./ama.md#its-folder). Kero's other files, such as its log and its sessions, are in its data folder ([Troubleshooting](./troubleshooting.md#where-kero-keeps-things)).

It uses Ghostty's syntax: one `key = value` per line, `#` for comments, and repeated lines for keys that hold lists. Where a key means what it means in Ghostty, it has Ghostty's name.

```ini
# ~/.config/kero/config
font-size = 14
theme = light:GitHub Light Default,dark:Catppuccin Mocha
cursor-style = bar

env = EDITOR=nvim
env = HOMEBREW_NO_AUTO_UPDATE=1

keybind = cmd+shift+d=pane.split.down
```

The file only needs what you change. Everything else keeps its default.

```sh
kero config edit              # open it in $VISUAL, else $EDITOR, else the system's text editor
kero config show              # every key with its current value, each with what it does
kero config show --defaults   # every key as Kero comes
kero config get font-size     # one key's value
kero config set font-size 14  # set one, as Settings does; no value restores its default
kero config check             # report unknown keys and bad values, and agents.toml's
kero config get --default pr-review-prompt > prompt.md            # Kero's own prompt, as its lines
kero config set --repo acme/web --file prompt.md review-prompt   # one repository's prompt
```

The [CLI reference](cli.md) describes the `--text`, `--default`, `--file` and `--repo` options.

**Settings › Advanced › Reset all settings** puts every key back to its default, the keyboard shortcuts too; your sessions stay. The Settings window's search field finds a setting by its name or its key.

## General

| Key                     | Default   | Description                                                   |
| ----------------------- | --------- | ------------------------------------------------------------- |
| `new-session-directory` | `current` | Where a new session starts: `current`, `project`, `home`, or a folder such as `~/Developer` |
| `session-name`          | `focused` | What names a session you haven't: `focused`, `lead` or `folder` ([more](./sessions.md#how-an-unnamed-session-is-named)) |
| `sidebar-rows`          | `detailed` | How the sidebar shows a session: `detailed`, with its status message, else its branch and changes, on a second line; or `compact`, on one line |
| `sidebar-session-count` | `true`    | Show, beside a project's name in the sidebar, how many sessions it holds |
| `focus-follows-mouse`   | `false`   | Focus the pane the pointer moves into                         |
| `confirm-close`         | `true`    | Ask before closing a pane that a program is running in        |
| `restore-sessions`      | `true`    | Start sessions again after kerod restarts, as after a reboot  |
| `resume-agents`         | `true`    | As sessions start again, resume the conversation of the agent each pane ran |
| `session-history`       | `false`   | List the agents' ended conversations in the sidebar, to resume or archive ([more](./sessions.md#ended-sessions)) |
| `macos-show-app-icon`   | `dock-and-menubar` | Where Kero's icon shows on macOS: `dock-and-menubar`, `dock` or `menubar`. While it's in the menu bar, closing the window keeps Kero running there. Windows and Linux always show it in the notification area, where closing the window does the same |
| `keep-computer-awake`   | `off`              | Keep this computer from sleeping: `off`; `on`, as long as Kero runs; or `agents`, while an agent on this machine works. The command palette and the menu of Kero's icon in the menu bar or notification area pick it too. Closing a Mac's lid still puts it to sleep |

## Appearance

| Key                  | Default  | Description                                                     |
| -------------------- | -------- | --------------------------------------------------------------- |
| `window-theme`       | `system` | The app's appearance: `system`, `light` or `dark`               |
| `language`           | `system` | The app's language: `system`, `en`, `ja` or `zh-Hans`           |
| `window-translucent` | `true`   | Let the desktop show through the window                         |
| `app-font`           | (empty)  | The font of the app's own text, not the terminals': empty for the system's. Kero carries Inter, Geist, Mona Sans, Public Sans, IBM Plex Sans, Plus Jakarta Sans, Manrope, Figtree, DM Serif Display and Playfair Display; any installed font works |
| `sessions-sidebar`   | `left`   | The side of the window the sessions' sidebar takes: `left` or `right`; the right sidebar and the viewer take the other |
| `pane-folder`        | `fit`    | What a pane's header shows of its folder: `hidden`, `folder` (its name), `full` (its path), or `fit`, the most of those that fits |
| `explorer-folder`    | `fit`    | What the viewer's header shows of its folder, as `pane-folder` |
| `dim-unfocused-terminals` | `true` | Fade the terminals you're not in, when a session has several panes |
| `dim-unfocused-files` | `false` | Fade the editor panes you're not in, when a session has several panes |
| `dim-unfocused-web` | `false` | Fade the browser panes you're not in, when a session has several panes |
| `dim-unfocused-explorer` | `false` | Fade the viewer while you're not in it |

## Terminal

| Key                   | Default | Description                                                              |
| --------------------- | ------- | ------------------------------------------------------------------------ |
| `theme`               | `paper` | The theme of the window, its panes and terminals: one of Kero's (`petal`, `mist`, `meadow`, `dusk`, `tide`, `apricot`, `aurora`, `dune`, `paper` or `plain`), any Ghostty theme, or one for each appearance, as `light:paper,dark:dusk` |
| `file-theme`          | `terminal` | The colors of code in editor panes and the viewer: `terminal` for the terminals' theme, else as `theme` |
| `font-family`         |         | Empty for JetBrains Mono Nerd Font, which Kero includes; `monospace` for the system's; or any installed family |
| `font-size`           | `13`    | In points                                                                |
| `font-weight`         | `400`   | `100` to `900`                                                           |
| `line-height`         | `1.22`  | A multiple of the font's                                                 |
| `cell-width`          | `1`     | The width of cells, a multiple of the font's, from `0.8` to `2`; the text keeps its size |
| `font-ligatures`      | `true`  | Join characters the way the font draws them                              |
| `font-feature`        |         | The font's OpenType features, as in Ghostty: `ss01` turns one on, `-calt` turns one off, `cv05=2` picks an alternate. Comma-separated or repeated, and applied after `font-ligatures` |
| `font-thicken`        | `false` | A heavier stroke, as in Ghostty                                          |
| `minimum-contrast`    | `3`     | The least contrast text keeps with its background, from `1` (none) to `21`, so that colors meant for a dark background stay readable on a light one, as in Ghostty |
| `window-padding-color` | `extend` | What the padding around a terminal's text shows: `background`, the terminal's background; `extend`, the colors of the cells beside it, but for a row left at the background; or `extend-always`, theirs always, as in Ghostty. With `background`, a program's bottom bar stays one row tall |
| `cursor-style`        | `block` | `block`, `bar` or `underline`; programs may change it                    |
| `cursor-style-blink`  | `true`  | Blink the cursor                                                         |
| `macos-option-as-alt` | `false` | Option sends Alt (Meta) to programs                                      |
| `copy-on-select`      | `false` | Copy what you select to the clipboard                                    |
| `font-zoom`           | `true`  | The wheel with Command held and Command+= / - change the font size       |
| `clipboard-read`      | `ask`   | Programs reading the clipboard (OSC 52): `ask`, `allow` or `deny`        |
| `right-click-action`  | `context-menu` | `context-menu`, `paste` or `copy-or-paste`                        |
| `mouse-scroll-multiplier` | `precision:1,discrete:3` | How far scrolling goes, as in Ghostty: `precision:` scales a touchpad's, `discrete:` is the rows a notch of a mouse wheel scrolls (on Windows, a notch at its 3-line setting); one number sets both, from `0.01` to `10000` |

`cell-width = 1.03` adds a little space between characters, and `0.95` takes a
little away; below `1`, wide letters can touch. Cells take whole pixels, so
values close together can look the same or differ by a pixel.

Your own themes are files in Ghostty's format in Ghostty's themes folder: `$XDG_CONFIG_HOME/ghostty/themes` when that is set, else `%LOCALAPPDATA%\ghostty\themes` on Windows and `~/.config/ghostty/themes` elsewhere. In Settings › Appearance, point at a theme in the Ghostty themes' menus to preview it in the window, and use Customize Theme to edit every color of the theme you use and save the result there as a theme of your own. Kero's own colors of a theme follow its other colors unless you choose them:

- **Background colors**: 2 to 4 colors blended from top to bottom under the cards, as Aurora's; else two shades of the theme's background.
- **Background glow**: the color that lights the window from the top right corner; else the highlight background.
- **Highlight**: icons, outlines, links, focus rings and the faint washes of selected rows; else the theme's cursor color, or its blue when the cursor is gray.
- **Highlight background**: the face of primary buttons, highlighted menu rows and pills, with white or near-black text, whichever reads better; else the highlight. A bright cursor can have quieter buttons.

Kero saves them on `# kero-wash:`, `# kero-glow:`, `# kero-highlight:` and `# kero-highlight-bg:` lines, which Ghostty reads as comments; a theme saved with a `# kero-accent:` line takes it as both highlights. **Export** copies the theme being edited, those lines too, as the text of its file; **Import…** takes such text, pasted, into the theme being edited, which is saved only when you click Save.

The file theme colors the editor panes and the viewer, whose code takes its 16 colors: keywords magenta, strings green, types yellow, functions blue, comments bright black. Settings › Appearance › File Colors chooses the file theme, the terminals' by default.

## Shell

| Key                | Default | Description                                                    |
| ------------------ | ------- | -------------------------------------------------------------- |
| `command`          |         | The shell of new panes; empty for your login shell             |
| `env`              |         | Added to every pane's environment as `NAME=value`; repeat it   |
| `scrollback-limit` | `4`     | The output each pane keeps, in megabytes; `0` for none         |

zsh starts with a `.zshenv` of Kero's, which sets `ZDOTDIR` back to yours (or
unsets it) and runs your startup files as zsh would. It then marks where each
prompt starts and ends, so that the terminal can clear the prompt when it
resizes before zsh draws it again. Without this, a prompt as wide as the
terminal, such as Powerlevel10k's, would leave a copy behind at each width.

## Notifications

| Key                 | Default | Description                                    |
| ------------------- | ------- | ---------------------------------------------- |
| `notify-on-waiting` | `true`  | When a session needs you                       |
| `notify-on-done`    | `true`  | When an agent finishes                         |
| `notify-on-error`   | `true`  | When a program reports it failed               |
| `notify-sound`      | `false` | Play a sound with notifications                |
| `dock-badge`        | `waiting` | What the Dock icon's badge counts: `waiting`, `waiting-and-unread` or `off` |
| `dock-bounce`       | `false` | Bounce the Dock icon once when a session comes to need you |
| `notify-children`   | `false` | Notify of an [orchestrator's](./orchestrators.md) child sessions too; off, only the orchestrator's own waiting and errors notify |

## Agents

| Key              | Default | Description                                         |
| ---------------- | ------- | --------------------------------------------------- |
| `remote-control` | `true`  | Let agents drive the app: `kero do`, `kero focus`, `kero browser` and `kero pr review` ([more](./agents.md#remote-control)) |
| `agent`          | `claude` | A command an agent session of the [New Session dialog](./sessions.md#new-session-dialog) may start, run in your shell as your own commands and functions are, as `cc` or `codex --full-auto`. Repeat it for each agent |
| `default-agent`  | `claude` | The agent the New Session dialog has chosen as it opens |
| `orchestrator-prompt` |  | An orchestrator's role prompt, its agent's first message, with `\n` between lines; `{goal}` in it is its goal, `{agent}` `default-agent`; empty for Kero's |
| `orchestrator-max-children` | `0` | How many of an orchestrator's child sessions may run at once: `kero new` refuses another; `0` for any number |
| `heavy-slots` | `2` | How many builds and test runs agents may run at once over the whole machine; another waits before it starts until one ends ([more](./agents.md#builds-and-tests)); `0` for any number |
| `heavy-command` |  | A command that counts as a build or test run for `heavy-slots`, as its start, such as `just build`; after a `!`, one that never counts, as `!make help`. Repeat it |
| `lower-agent-priority` | `true` | Run agents, and the builds they start, below normal priority, so that your desktop stays quick (Windows) |
| `orchestrator-agent-args` |  | Arguments an orchestrator's agent gets after its command, whichever agent it runs, as `--model opus`, read as the shell reads them; when it resumes too |
| `ama-agent` |  | The agent command [Ama](./ama.md) runs, from its next chat on; empty for `default-agent`'s |
| `ama-agent-args` |  | Arguments Ama's agent gets after its command, whichever agent it runs, as `--model sonnet`; when it resumes too |
| `ama-prompt` |  | Ama's role prompt, which Kero writes into `CLAUDE.md` and `AGENTS.md` in its folder, with `\n` between lines; empty for Kero's |
| `ama-font-size` | `0` | The size of the text in Ama's window, in points; `0` for a point under `font-size` |
| `ama-hide-status-line` | `true` | Hide Claude Code's status line for Ama alone, with an empty one in `.claude/settings.json` in Ama's folder; your own Claude Code settings stay as they are |
| `resume-command-claude` |  | The command that resumes a Claude Code conversation, as Resume, the [search](./sessions.md#search) and restoring sessions start it, run in your shell as your own commands and functions are, as `cc --yolo --resume {session}`; `{session}` in it is the conversation's ID, else the ID goes at its end; empty for `claude --resume {session}` |
| `resume-command-codex` |  | The same for Codex; empty for `codex resume {session}` |
| `resume-command-pi` |  | The same for Pi; empty for `pi --session {session}` |
| `resume-command-opencode` |  | The same for OpenCode; empty for `opencode --session {session}` |
| `resume-command-agy` |  | The same for Antigravity CLI; empty for `agy --conversation {session}` |

## Hosts

Other machines whose sessions the app shows, and `kero -H` reaches. See [Remote Hosts](./remote.md).

| Key            | Default | Description |
| -------------- | ------- | ----------- |
| `host`         |         | A host, as `name=address`: `me@devbox` or `ssh://…` over SSH, `wsl://distro`, `http(s)://…` for kerod's tailnet listener. Add ` remote-control` after it to let its programs drive the app, and ` color=teal` (red, orange, amber, green, teal, blue, purple or pink) to mark its sessions. Repeat it for each host |
| `listen`       |         | Let Kero on other machines reach this one: `tailnet://:7373` on its Tailscale addresses, `tailnet-serve://` for Tailscale Serve. Repeat it for each |
| `listen-allow` |         | Who besides the machine's owner may connect: a tailnet login, `tag:name`, or `*` for anyone on the tailnet. Repeat it for each |
| `remote-updates` | `false` | Let Kero on your other machines update the Kero app here to its version, which relaunches it |

## Git

| Key           | Default | Description                                                                                       |
| ------------- | ------- | ------------------------------------------------------------------------------------------------- |
| `git-status`  | `true`  | Show each session's branch and [changes](./changes.md)                                            |
| `diff-layout` | `auto`  | Diffs of the Changes tab: `unified`, `split` (side by side), or `auto`, side by side once they're wide |
| `wrap-lines`  | `false` | Wrap the long lines of diffs and of files from Files rather than scrolling them sideways          |
| `branch-max-age` | `0` | Hide from the branch switcher the branches with no commit in that many weeks, unless its filter finds them; `0` hides none |
| `worktree-base` | `default` | What a [session's own worktree](./worktrees.md) branches from, for a new branch you name: `default`, the repository's default branch, or `current`, the branch of the project's folder |
| `worktree-dir` |        | Where sessions' own worktrees go, each under its repository's name; empty for `.kero/worktrees` in the repository |
| `worktree-from-origin` | `true` | Fetch the base branch before making a session's own worktree, and branch from the remote's copy; from the local branch when the fetch fails, as offline, or the local branch has commits the remote's lacks |
| `worktree-branch-prefix` | `semantic` | What goes before a branch Kero [names from a new worktree's task](./sessions.md#new-session-dialog): `semantic`, the kind of the work, as `feat/` or `fix/`; `static`, `worktree-branch-static-prefix`; or `custom`, what `worktree-branch-prompt` asks for |
| `worktree-branch-static-prefix` | `kero/` | The prefix while `worktree-branch-prefix` is `static`; `{type}` in it is the kind of the work |
| `worktree-branch-prompt` |        | How a new worktree's branch is named from its task, over Kero's own, with `\n` between lines |
| `worktree-cleanup-enabled` | `false` | [Remove the worktrees Kero made](./worktrees.md#cleaning-up-worktrees) as Kero starts and hourly, once one of the rules below says so |
| `worktree-cleanup-inactive-days` | `30` | Remove a worktree with no commit, checkout or session in it for that many days; `0` for never |
| `worktree-cleanup-merged` | `true` | Remove a worktree once its branch's pull request on GitHub merged, at the commit the worktree is on |
| `worktree-cleanup-unchanged` | `false` | Remove a worktree with no commit of its own beyond the default branch |
| `worktree-cleanup-closed` | `false` | Remove a worktree once no session is left in it |
| `worktree-cleanup-project` |  | A project's own cleanup, by its folder: `<folder>=off`, or `<folder>=` and rules, comma-separated, of `inactive:<days>`, `merged`, `unchanged` and `closed`; repeat it |
| `commit-message-command` |  | The command that [writes a commit message](./changes.md#committing) of what's staged, run in your shell and given the prompt on its stdin, as `llm -m gpt-5`; `{session}` in it is the ID of the pane's agent's conversation, to fork it, as `cc -p --resume {session} --fork-session`; empty for a fork of the conversation of the agent in the pane, else a new run of Claude Code's or Codex's |
| `commit-message-prompt` |  | How the agent writes a commit message: the instructions before the recent commits and the staged diff; empty for Kero's own, which Settings › Git shows. Write a line break as `\n` |
| `pr-message-prompt` |  | How the agent writes a [pull request](./pull-requests.md#new-pull-request)'s title and description, as `commit-message-prompt` |
| `pr-notify` | `review` | Which new pull requests of your projects' GitHub repositories [notify you](./pull-requests.md#pull-request-notifications): `review`, those that ask for your review; `all`, every one someone else opens; `off`, none, which stops checking |
| `pr-poll-interval` | `5` | How often Kero checks for new pull requests, in minutes |
| `pr-watch-wake` | `all` | What of a [session's pull request](./pull-requests.md#a-session-s-pull-request) wakes the agent in the session: `all`, failing and passing checks, others' comments and reviews, and merge conflicts; `failures`, failing checks and merge conflicts; `off`, nothing, which stops watching |
| `review-command` |  | The agent command that [reviews](./pull-requests.md#reviewing-with-an-agent) a repository's pull requests, as `owner/name=codex --full-auto`; empty for `claude`. The agent gets the prompt as one argument, in place of `{prompt}`, else after the command; the pull request's placeholders work in it too. Repeat it for each repository |
| `review-prompt` |  | What the review agent is asked, as `owner/name=/code-review {ticket} #{number}`; empty for Kero's own. Write a line break as `\n`. Repeat it for each repository |
| `pr-review-prompt` |  | What a [review](./pull-requests.md#reviewing-with-an-agent) agent is asked, for every repository without its own `review-prompt`; empty for Kero's own. Write a line break as `\n` |
| `pr-guide-prompt` |  | What the agent that writes a pull request's [review guide](./pull-requests.md#review-guides) is asked; empty for Kero's own. Write a line break as `\n` |
| `repo-commit-message-prompt` |  | A repository's own `commit-message-prompt`, as `owner/name=Write in Finnish`. Repeat it for each repository |
| `repo-pr-message-prompt` |  | A repository's own `pr-message-prompt`, as `repo-commit-message-prompt` |
| `repo-merge-method` |  | How a repository's pull requests [merge](./pull-requests.md#merging-and-other-actions) by default, as `owner/name=rebase`: `merge`, `squash` or `rebase`. Without one, the first the repository allows of squash, merge and rebase |

## Files

| Key      | Default | Description                                                                                                                        |
| -------- | ------- | ---------------------------------------------------------------------------------------------------------------------------------- |
| `editor` | empty   | The command **Open in Editor** runs with a file's path, as `code`, `zed` or `"C:\Tools\editor.exe" -n`: empty opens a file with the app the system opens it with, and a folder with the app the system opens text files with |
| `files-hidden` | `true` | Show dotfiles in the Files tab |

## Browser

| Key                   | Default                    | Description                                                                         |
| --------------------- | -------------------------- | ----------------------------------------------------------------------------------- |
| `browser-block-ads`   | `true`                     | [Block ads and trackers](./panes.md#blocking-ads) in browser panes                  |
| `browser-filter-list` | `easylist`, `easyprivacy`  | A filter list to block with. Repeat it for each list; leave it empty for none       |
| `browser-devtools`    | `false`                    | Open a [DevTools port](./panes.md#driving-panes-with-devtools-tools) on `127.0.0.1` for Playwright and chrome-devtools-mcp, as Kero starts. Windows only |
| `browser-devtools-port` | `9222`                   | The port `browser-devtools` opens; `0` for one the browser picks, which `kero browser devtools` prints |

`browser-filter-list` takes the lists Kero offers by name, or the `https://` URL of any list in Adblock Plus syntax:

| Name               | List                                                                |
| ------------------ | ------------------------------------------------------------------- |
| `easylist`         | EasyList: ads                                                       |
| `easyprivacy`      | EasyPrivacy: trackers and analytics                                 |
| `peter-lowe`       | Peter Lowe's list: ad and tracker servers                           |
| `easylist-china`   | EasyList China: ads on Chinese sites                                |
| `fanboy-cookie`    | EasyList Cookie List: cookie notices and consent banners            |
| `fanboy-social`    | Fanboy's Social Blocking List: social media buttons and embeds      |
| `fanboy-annoyance` | Fanboy's Annoyance List: pop-ups and prompts, with the two above    |

```ini
browser-filter-list = easylist
browser-filter-list = easyprivacy
browser-filter-list = fanboy-cookie
browser-filter-list = https://example.com/my-filters.txt
```

## Keyboard

`keybind` rebinds an action, as `<keys>=<action>`. Repeat it for each binding. Use `unbind` as the action to free keys.

Keys are modifiers and a key joined by `+`. `cmd` (or `super`, `command`) is ⌘ on macOS and <kbd>Ctrl</kbd> on Windows and Linux; `ctrl` (`control`) is <kbd>Ctrl</kbd>; `alt` (`opt`, `option`) is <kbd>Alt</kbd> or <kbd>⌥</kbd>; and `shift`. A key is a letter, a digit or a punctuation mark, or `enter` (`return`), `tab`, `space`, `backspace`, `delete`, `escape` (`esc`), `up`, `down`, `left`, `right`, `home`, `end`, `pageup`, `pagedown`, and `plus` for <kbd>+</kbd>. So `cmd+shift+d` below is <kbd>Ctrl</kbd> <kbd>Shift</kbd> <kbd>D</kbd> on Windows.

```ini
keybind = cmd+shift+d=pane.split.down
keybind = cmd+k=palette.open
keybind = cmd+b=unbind
```

Run `kero actions` for every action id, and see [Keyboard Shortcuts](./shortcuts.md) for the defaults.
