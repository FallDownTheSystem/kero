---
title: Command Line
description: Drive Kero sessions and panes from a shell or a script with the kero CLI.
---

# Command Line

The `kero` command drives sessions from any shell: yours, a script's or an agent's. Install it with **Kero › Install Command Line Tool…**.

`kero help` prints every command and option, and `kero version` the version of Kero and of the protocol kerod speaks. `kero list` is `kero ls`, `kero capture` is `kero read`, and `kero kill` is `kero close`.

## Targets

Most commands take a **target**: a session or a pane. A target can be:

- an id, or any unique prefix of it
- a session's name
- a session, which stands for its focused pane

Inside Kero, `$KERO_SESSION` and `$KERO_PANE` name the session and pane a command runs in, and they're the default target.

## Sessions and panes

```sh
kero ls                          # every session and its panes
kero ls -p api -s waiting,error  # a project's, in these statuses; -a: on every host too
kero new -n api -d ~/code/api    # start a session, print its id
kero new -- npm run dev          # start one running a command
kero split --down -- npm test    # a pane beside this one
kero split --url localhost:3000  # a browser pane showing a page
kero split --file src/main.go    # an editor pane of a file
kero split --file plan.md --preview   # a Markdown file, shown as it reads
kero split --url docs/brief.html # a local HTML page
kero new --file notes/plan.md    # a session of an editor, of a file its save makes
kero rename api backend          # rename a session
kero focus backend               # show it in the app
kero close backend               # end a session (or, given a pane, the pane)
kero close fix-login --remove-worktree   # and remove its own worktree
kero restart <pane>              # start an exited pane's shell again
kero worktree list               # the worktrees: sessions, Kero's, what removing loses, cleanup
kero worktree status             # this session's worktree, setup, pull request, and handoff
kero worktree handoff fix-login  # move this agent's session into fix-login's worktree, made when it has none
kero worktree handoff --main     # move it back to the main checkout
kero new --orchestrator --goal "Ship the login page"   # an orchestrator, which starts child sessions
kero orchestrator backend [on|off]  # make a session an orchestrator, or an ordinary one again
kero parent fix-login boss       # make an open session a child of orchestrator boss (none: of none)
kero close boss --children       # an orchestrator and its children
kero report --to-parent "Done: tests pass"   # a child's summary, to its orchestrator
```

`kero worktree handoff` takes a branch or a worktree's folder to move to, or `--main` for the main checkout; `--base <ref>`, the branch a new one starts from; `--prompt <text|->`, what the agent goes on with once it starts again there; and `--pane <id>`, to move another session's agent ([more](./worktrees.md#moving-a-session-into-a-worktree)).

`kero new` options:

| Flag                        | Meaning                                         |
| --------------------------- | ----------------------------------------------- |
| `-p`, `--project <name\|id>` | The project to put it in (default: by directory) |
| `-n`, `--name <name>`       | Name the session                                |
| `-d`, `--dir <dir>`         | Start it there (default: the current directory) |
| `-f`, `--focus`             | Show it in the app                              |
| `-w`, `--wait`              | Wait for its command to end, and exit with its status |
| `-u`, `--url <url>`         | Open a browser showing the page instead of a shell; a path to a local file shows that file |
| `--file <path>`             | Open an editor of the file instead of a shell   |
| `--preview`                 | With `--file` of a Markdown file, show it as it reads rather than its text |
| `--worktree <branch>`       | Start it in a git worktree of its own, on a new branch ([more](./worktrees.md)) |
| `--base <ref>`              | The branch the worktree's starts from (default: the default branch) |
| `--orchestrator`            | Start an [orchestrator](./orchestrators.md): its agent, the command given or `default-agent`, starts on the role prompt |
| `--goal <text>`             | The orchestrator's goal                         |
| `--parent <session\|none>`  | The orchestrator the session is a child of (default: the one of the session it's run in, if any); `none` for none |

## Typing and reading

```sh
kero send api "npm run migrate" --enter   # type text, then press Enter
kero send api -e 'y\n'                    # interpret \n \r \t \e \xHH escapes
kero key api ctrl+c                       # press keys
kero read api -n 40                       # the last 40 lines on screen
kero read api -a                          # the screen with its scrollback
kero read review --reply                  # its agent's last reply, whole
```

`kero read --reply` reads the last reply from the agent's transcript, of Claude Code, Codex and Pi, so a reply longer than the screen comes whole.

`kero key` understands `enter`, `tab`, `escape`, `up`, `down`, `left`, `right`, `backspace`, and modifiers such as `ctrl+c` or `ctrl+d`.

## Waiting

```sh
kero wait api                             # until it stops working
kero wait api --for waiting,error --timeout 10m
kero prompt review "summarize the diff"   # send + Enter, wait, print the screen
kero message login-form "Use Postgres"    # a message to its agent, labelled with whom it is from
```

`kero wait` prints the pane's status when it returns. `kero prompt` pastes the text, so that its lines reach an agent as one prompt, presses Enter once the agent has it, waits until the pane stops working, then prints its screen. It's the quickest way to ask another agent something.

### Waiting for a command

A command such as `make test` doesn't show as *working*, so to wait for one to finish, start it with `--wait`. `kero` then exits with the command's own status:

```sh
if kero split --down --wait -- make test; then
  echo "tests passed"
fi
```

`kero wait --exit` does the same for a pane that is already running a command it started with:

```sh
pane=$(kero split --down -- go test ./...)
# … do other things …
kero wait "$pane" --exit --timeout 10m
echo "go test exited with $?"
```

The pane stays open after the command, with its output, so you can `kero read` it. Waiting for a command doesn't work with `cmd` as the shell, which can't tell when one ends.

## Watching

`kero events` prints what happens to sessions and panes as it happens, one line per event, until you stop it. A script can follow every agent at once this way, without polling `kero status`.

```sh
kero events                               # every session
kero events api                           # one session, or one pane
kero events -p kero                       # one project's sessions
kero events --for waiting,error           # only panes going to these statuses
kero events --json | jq -r .name          # one JSON object per line
kero events --for waiting --once          # exit after the first one
```

```
12:04:31  api x78n9ss  working → waiting  Allow Bash: rm -rf dist?
12:04:40  api  renamed api → backend
```

| Event | When | Fields |
| --- | --- | --- |
| `pane.status` | A pane's status changes | `pane`, `from`, `to`, `message`, `kind`, `agent`; `exitCode` when it goes to exited |
| `command.exited` | The command a pane started with ends, and its shell goes on | `pane`, `exitCode` |
| `pane.created`, `pane.closed` | A pane starts or closes | `pane` |
| `session.created`, `session.closed` | A session starts or closes | |
| `session.renamed` | A session's name changes | `from`, `to` |
| `session.moved` | A session moves to another project | `from`, `to`, the projects' ids |
| `notice` | A program in a session sends a desktop notification | `pane`, `title`, `body` |

With `--json`, every event also has `event`, `time` (unix ms), `session`, `project` and `name`, the session's name as the sidebar shows it.

`kero events` reports what changes from now on: for what is there already, use `kero ls --json`. Given a target, it stops when the target closes. `--once` exits after the first event that matches, with `1` if the target closes first or `--timeout` passes. kerod sends its state when it settles, so a status that lasts only a moment, such as a blip of working, may not show.

## Browsing

`kero browser` drives a browser pane's page the way `kero send` and `kero read` drive a terminal: it clicks, types, reads the page and takes pictures of it. Its target is a browser pane, or a session, for its browser. With no target, it drives the browser of the session it runs in.

```sh
kero split --url localhost:3000            # open the page, print the pane's id
kero browser open localhost:3000/todos     # go to a page, and wait for it to load
kero browser snapshot                      # what's on the page, each element with a ref
kero browser type --ref e3 "Buy milk" --enter
kero browser click --ref e5
kero browser wait '.todo-list li'          # until an element shows
kero browser wait --text "1 item left"     # until the text shows
kero browser text                          # the page's text
kero browser text h1                       # an element's
kero browser click 'button[type=submit]'
kero browser screenshot -o page.png
kero browser eval 'document.title'
kero browser console --errors              # what the page threw and logged, with file and line
kero browser network --failed              # requests that failed or answered 4xx/5xx
kero browser emulate device iphone-15      # show the page as a phone does
```

| Command                         | What it does |
| ------------------------------- | ------------ |
| `open <url>`                    | Go to a page, and wait for it to load |
| `back`, `forward`, `reload`     | Go back or forward, or load the page again, and wait for it |
| `text [selector]`               | Print the page's visible text, or the first matching element's |
| `html [selector]`               | Print the page's HTML, or the element's |
| `snapshot [selector]`           | Print what the page shows as a tree of roles and names (`button "Add"`, `textbox "Email"`), each element with a ref, or the element's part of it |
| `click <selector>`              | Click the element, as a mouse does |
| `type <selector> <text…>`       | Type text into a field, in place of what it holds; `--enter` presses Enter after it, which submits its form |
| `wait [selector] [--text text]` | Wait until the element shows, or the text does; with neither, until the page loads |
| `tools list`                    | List the page's WebMCP tools, with descriptions, schemas and the `origin` of the document that offers each: the top-level document's by name, its frames' as `<frame id>:<name>`. A frame publishes with `registerTool`, where a frame of another site needs `allow="tools"` and `exposedTo` naming the page's origin, or with the [WebMCP frame adapter](https://github.com/FallDownTheSystem/WebMCP#publish-actions), which only frames placed directly in the page use. Frame tools are listed after the page's own, up to 256 tools in total and 1 MB of their metadata; past that, some are left out. Kero provides the registration API on secure pages and their frames, including localhost, if absent. |
| `tools call <name> [input]`     | Call a tool on the current page, in the document that offers it. Pass the JSON object as one quoted argument, or `-` for stdin (default `{}`). Use `--origin https://example.org` to refuse a call if the pane changes sites; for a frame tool it still checks the page's origin, not the frame's. A frame tool's name reaches its frame only while the frame shows a page of the same origin, and the page has not reloaded: list again after either |
| `eval <js…>`                    | Run JavaScript in the page and print its value: a string as it is, anything else as JSON |
| `screenshot [-o file.png]`      | Save a picture of the page, and print where; `-o -` writes it to stdout |
| `cookies save [file]`           | Save the browser's cookies to a file, or print them; `--domain` keeps a site's |
| `cookies load <file>`           | Load cookies from a file; `--domain` loads a site's |
| `cookies import <chrome\|edge>`  | Copy your own browser's cookies as it runs, and the localStorage and IndexedDB of the sites of its open tabs, which signs the panes in where you are there; `--domain` copies a site's ([how](./panes.md#signing-in-with-your-browsers-cookies)) |
| `wait-message [--json]`         | Wait for the next message the page sends with [`window.kero.send`](./panes.md#sending-to-an-agent-from-a-page), and print it, labelled with the page; `--json` prints its `id`, `from`, `label`, `url`, `title`, `text` and `at` |
| `pick`                          | Turn on Pick mode, for the user to pick elements and write a note on each; the picks come to the page's agent as a message ([more](./panes.md#picking-elements-for-an-agent)) |
| `console [--errors] [--clear]`  | Print what the page logged with `console.*`, the errors it threw and the promises none caught, and what the browser told of, such as CORS errors and failed loads, each with its file and line; `--errors` prints only errors, `--clear` empties the log after |
| `network [--failed] [--url text] [--clear]` | Print the page's requests, a line each: its `#id`, method, status, type, size, time and URL, and why one failed (`net::ERR_…`, `CORS …`, `blocked: …`); `--failed` prints only those that failed or answered 4xx or 5xx, `--url` those whose URL has the text |
| `network body <id> [-o file]`   | Print the body of a response of the list, or save it to a file |
| `emulate device <name>`         | Show the page as a phone or a tablet does: its viewport, scale, touch and user agent; `emulate device` lists them (`iphone-se`, `iphone-15`, `iphone-15-pro-max`, `pixel-8`, `galaxy-s24`, `ipad`, `ipad-pro`) |
| `emulate viewport <w>x<h>`      | Lay the page out at a size; `--scale` sets the device's pixels to a CSS pixel, `--mobile` lays it out as a phone does, `--touch` has it take touches; `none` undoes it |
| `emulate user-agent <ua…>`      | Send another user agent; `none` undoes it |
| `emulate network <preset>`      | Slow the network (`slow-3g`, `3g`, `4g`), take it `offline`, or not (`none`) |
| `emulate [reset]`               | Print what the page is shown as, or with `reset`, show it as it is again |

`wait-message` waits as long as it takes, unless `--timeout` says otherwise, and fails with `timed out` when nothing came: an agent waits again, with a timeout under its shell tool's own. It needs no Remote Control.

Selectors are CSS selectors; quote them in the shell. Anywhere a command takes a selector, `--ref` takes a ref from `snapshot` in its place: `kero browser click --ref e5`. An element keeps its ref until the page goes to another, and a ref whose element is gone fails rather than guess another. Commands that need an element wait for it to appear, and `--timeout` (default `10s`) sets how long they, and the page loads, may take. `type` and `eval` take `-` for text from stdin.

Clicking and typing send the events a real mouse and keyboard would, so pages built with React and other frameworks see them. Every command works on any browser pane, shown or not: a screenshot of a pane not on screen takes no focus from what you are doing.

Browser panes share their cookies, and keep them when Kero restarts. `cookies` saves them in Playwright's storage state, as JSON, or for a file named `.txt`, as a Netscape `cookies.txt`, which curl and browser extensions write; `load` reads either. Cookies sign you in to sites: share their file only with what you'd trust with your logins. They stay on this Mac, so programs on a host can't save or load them. `import` prints what it left out to stderr. It needs remote debugging on in Chrome (144 or later) or Edge, at `chrome://inspect/#remote-debugging`, and waits up to two minutes, or `--timeout`, for you to allow it in the browser's dialog; it also takes the user data directory of a browser started with `--user-data-dir`.

`console` and `network` keep what came since the pane's page was made, its first load too, up to the last 1,000 of each; `--clear` empties them, so that the next read shows only what a reload or a click caused. `--json` prints their fields, and `emulate`'s. What `emulate` sets lasts while the pane is open, through reloads and other pages. `network` and `emulate` use the DevTools Protocol, which browser panes have on Windows only; on macOS and Linux, `console` has what the page's current document logged.

Like `kero do`, `kero browser` needs Remote Control, in **Settings › Agents**, and the app to be open.

On Windows, tools built on the DevTools protocol, such as Playwright and chrome-devtools-mcp, can drive the panes too, through the port **DevTools port** opens ([how](./panes.md#driving-panes-with-devtools-tools)). `kero browser devtools` prints the port, and each pane's page there, by its target id, URL and title; `--json` prints them as JSON. It needs no Remote Control.

## Past conversations

```sh
kero history                     # agents' conversations panes ran, the last to run first
kero history -p kero -n 50       # one project's, up to 50
kero history login --json        # those matching "login", as JSON
kero resume 13b9                 # resume one: its id, a prefix of it, or its name
kero resume fix-login -f         # and show it in the app
kero resume 13b9 --parent boss   # as a child of orchestrator boss (none: of none)
```

`kero resume` starts a session that resumes the conversation, in its directory and project, and prints the session's id. A conversation a pane still runs gives that session instead. A child's conversation is its orchestrator's child again while that is open, and one resumed from an orchestrator becomes its child, as with `kero new`; `--parent` sets it. See [Past conversations](./sessions.md#past-conversations).

## Status

```sh
kero status api --json                    # status, program, directory
kero report working "Running migrations"  # report your own status
kero notify "Need your input"             # flag this pane as needing you
```

See [Status & Notifications](./status.md) for the states.

To run a build or test run once one of `heavy-slots`' slots is free, holding it while it runs, for an agent whose builds Kero's hook doesn't hold ([more](./agents.md#builds-and-tests)):

```sh
kero lock heavy -- go test ./...
kero lock heavy --timeout 5m -- npm run build   # then run anyway
```

## Changes

```sh
kero diff                                 # the pane's uncommitted changes, as git diff prints them
kero diff --turn                          # what its agent changed in its last turn
kero diff review --branch                 # since the default branch
```

See [Changes](./changes.md).

## Draft reviews

An agent that reviews a pull request writes its comments to a [draft review](./pull-requests.md#draft-reviews), which you post from Kero. Lines are the file's lines at the pull request's head, or of the base with `--base`, and must be in the pull request's diff:

```sh
kero pr comment src/parse.go:42 "This drops the last token."
kero pr comment src/parse.go:40-44 -      # the text from stdin
kero pr comment src/api.go "Split this file?"   # the whole file
kero pr summary "Two bugs in the parser."
kero pr show                              # the draft, each comment with its id
kero pr edit 3 "Clearer text"
kero pr delete 3
```

In a review started from Kero, the pane knows its pull request; elsewhere, name it with `--pr <number>`, once the review has a draft: **Start Draft** on the pull request starts one.

## Review guides

An agent writes a pull request's [review guide](./pull-requests.md#review-guides), the tour of its Guide tab, with `kero pr guide`. Stops go in the order added, or nth with `--at <n>`; lines must show some of the pull request's diff, and a path alone is the whole file. Nothing of it goes to GitHub:

```sh
kero pr guide summary "Moves retries onto a queue."
kero pr guide stop src/queue.go:10-42 --title "The new queue" "Why it exists."
kero pr guide stop src/api.go:88 --title "Who enqueues" --closely   # Look closely
kero pr guide stop testdata/golden.txt --title "Snapshots"          # the whole file
kero pr guide show                        # the guide, each stop with its id
kero pr guide edit 2 --title "Clearer"    # or move 2 --at 1, delete 2
kero pr guide clear                       # start the tour again
```

In a guide started from Kero, the pane knows its pull request; elsewhere, name it with `--pr <number>`.

A session's [pull request](./pull-requests.md#a-session-s-pull-request), which Kero watches for the session's agent:

```sh
kero pr link                 # the open pull request of the session's branch
kero pr link 123             # or its number, or its URL
kero pr status --json        # how it stands: checks, failed checks, conflicts
kero pr unlink
```

Act on a pull request on GitHub, as the user signed in to `gh`: give its number, or leave it out for the session's linked one. A merge takes the repository's default method (**Repository Setup**'s, else the first it allows of squash, merge and rebase) unless given one:

```sh
kero pr state 123                          # open, draft, whether it merges, and by which methods
kero pr ready 123                          # or draft, close, reopen
kero pr update-branch 123 --rebase         # bring its branch up to date with its base
kero pr merge 123 --squash --delete-branch # or --merge, --rebase; --head <sha> merges only at that commit
kero pr merge 123 --auto                   # once its requirements are met; --disable-auto stops it
kero pr delete-branch 123                  # once it's closed or merged
kero pr checkout 123                       # its branch here, refusing a worktree with changes
kero pr checkout 123 --worktree -- claude  # a new session in a worktree of its own; prints its id
```

Stacked pull requests ([Stacks](./pull-requests.md#stacks)):

```sh
kero pr stack 42                       # the stack it's in, how each stands, and what it needs
kero pr stack update 42                # put each branch back on the one below, and push them; --trunk, --keep, --continue, --abort
kero pr stack open parser printer      # open pull requests of branches that build on one another, as drafts; --on 41 on top of one
kero pr stack link 41 42               # make a stack of open ones that go into one another
kero pr merge 43 --with 41,42          # merging one merges those below it, which --with names
```

A worktree that has the pull request already is used as it is: `kero pr checkout` says where, and with `--worktree` prints the session working there, or starts one there.

## Configuration and setup

```sh
kero config path                 # where the configuration file is
kero config show                 # every key with its value
kero config show --defaults      # every key as kero comes
kero config edit                 # open it in $EDITOR
kero config check                # report unknown keys and bad values, and agents.toml's
kero projects                    # list projects, in the sidebar's order
kero projects move <project> top # move one: top, bottom, up, down or a position (1 is the top)
kero skill setup                 # teach coding agents to use kero
kero daemon status|stop|restart  # manage kerod
kero daemon install-service      # run kerod with the machine (systemd, launchd)
kero daemon serve                # run kerod in the foreground, for a service manager
kero clients                     # who is connected to kerod
```

### Move empty projects to Inactive

```sh
kero projects --json            # inspect before moving anything
kero projects inactive my-app   # move just this empty project to Inactive
kero projects active my-app     # bring it back and restart its seven-day clock
```

Each JSON project keeps its ID, name and other fields. `section` is the current sidebar section (`active` or `inactive`), including automatic moves; `sessionCount` counts sessions of every status. Only rows with `canMarkInactive: true` are candidates for cleanup. Choose the intended projects; neither command removes a project or closes sessions, and neither accepts `--force`. Use an ID, a name, or a unique ID prefix. For a remote project, use the same `-H <host>` before `projects` for listing and moving.

## Other machines

`-H <host>` before the command, or `$KERO_HOST`, points a command that acts on sessions at kerod on another machine: a host you added, or an address such as `me@devbox` or `wsl://Ubuntu`. See [Remote Hosts](./remote.md).

```sh
kero hosts                       # the hosts you added
kero hosts add devbox me@devbox  # add one, which the app shows too
kero hosts check devbox          # connect, and say how it went
kero hosts install devbox        # install Kero there, over SSH
kero ls --all                    # the sessions here and on every host
kero -H devbox ls
kero -H devbox new -n review -- claude
kero -H devbox daemon update     # update Kero there to this one's version
```

Inside a pane, `kero` talks to the kerod of the machine the pane runs on, wherever the app is.

`kero ls --all` asks every host at once and lists each one's sessions under the name `-H` takes, `local` for this machine. A host out of reach says why in place of its sessions. With `--json`, it prints a list of `{host, addr, error, sessions}`.

## Managing Kero

What the sidebar, its menus and Settings do, these commands do from a shell. [Ama](./ama.md) works with them:

```sh
kero ls -p api --status waiting                # a project's sessions, in these statuses
kero projects add ~/code/api -n api            # prints its id
kero projects rename api backend
kero projects add-dir api ~/code/sdk           # its pull requests list in api's Review tab
kero projects remove-dir api ~/code/sdk
kero projects remove backend --force           # its sessions close too
kero move <session> <project>
kero close --all -p api --status idle,exited --dry-run   # which would close
kero close --all -p api --status idle,exited
kero worktree create fix-login -p api -- claude "fix the login"
kero worktree remove fix-login -p api --branch # its branch too
kero worktree cleanup --dry-run                # what the automatic cleanup would remove
kero worktree prune -p api
kero pr list -p api
kero pr review 123 -p api                      # as the Review tab starts one
kero config get default-agent
kero config set notify-on-done false           # as Settings writes it
kero config get --default pr-review-prompt > prompt.md   # Kero's own prompt, as its lines
kero config set --file prompt.md pr-review-prompt
kero config set --repo acme/web --file prompt.md review-prompt   # one repository's alone
```

`kero close` with `--all`, `-p` or `--status` never closes Ama's session, nor the one it runs in. `kero worktree remove` removes a worktree as the History tab does: a worktree Kero made for a session closes that session, and one that other sessions work in stays. `kero pr review` needs the app open, and Remote Control unless Ama runs it. `kero config set` with no value restores the default. For a list setting, give each value as a separate argument, or none to empty it.

Every setting in the Settings window has a key, a GitHub repository's own settings too. The options of `kero config get` and `set` go before the key:

- `--text` gives or takes a prompt as its lines, not with the `\n` the file writes.
- `--default` gives Kero's own value. A prompt setting left empty uses Kero's own prompt, and `--default` prints that prompt.
- `--file <path>` sets the value from a file, or from stdin with `-`.
- `--repo <owner>/<name>` reads or sets that repository's line of a key such as `review-prompt` alone, and keeps the other repositories' lines.

Your [assistants](./assistants.md) are managed with `kero assistants`: `ls`, `show`, `news`, `reports`, `create`, `edit`, `pause`, `resume`, `run`, `start`, `remove`, and `report`, which an assistant reports to you with. `kero assistants help` lists their options. An assistant's id or name names its session too, for `kero message`, `kero read`, `kero status` and `kero focus`; `kero close --all` never closes one.

## Running app actions

`kero do` runs the app's actions, as its menus do: those `kero actions` lists, which need no dialog or focus of yours. Others, such as **Quit and End All Sessions…**, **New Session in Worktree…**, **Rename Session** or **Find**, are the menus' alone, and `kero do` says `no action`. It needs Remote Control, which is on by default in **Settings › Agents**, and the app open; Ama needs no Remote Control.

```sh
kero actions                     # list them, with their keys
kero do pane.split.right
kero do pane.browser url=localhost:3000
kero do sidebar.toggle
kero do files.show path=src/main.go
```

Some actions take arguments, as `key=value`:

| Action | Arguments |
| --- | --- |
| `session.new` | `dir=` a folder to start it in, or `project=` a project |
| `session.newHome` | `project=` |
| `pane.browser` | `url=` the page |
| `files.show` | `path=` a file to open in the viewer, or a folder to open in the tree |
| `search.show` | `query=` the text to search for |
| `history.show` | `path=` a file or folder, for its history alone |

A relative `path=` or `dir=` is of the folder you run `kero do` in.

`kero do pane.preview` shows an editor pane's Markdown file as it reads, or its text again: `on`, `off`, or toggled when you say neither. It acts on the pane `pane=` names, else on your session's editor pane of a Markdown file. It sets what kerod keeps of the pane, as `kero split --preview` does, so it needs neither Remote Control nor the app open.

```sh
kero do pane.preview on
kero do pane.preview off pane=4f2a
```

## Exit status

| Code | Meaning                              |
| ---- | ------------------------------------ |
| `0`  | OK                                   |
| `1`  | Failed                               |
| `2`  | Bad usage                            |
| `3`  | No such target, or an ambiguous one  |
| `4`  | kerod is unreachable                 |

Commands that wait for a program, `kero wait --exit` and `--wait`, exit with the program's status instead, as does `kero wait` when the pane's shell exits with an error. A wait that times out exits with `1`.

Add `--json` to `ls`, `status` and `projects` for machine-readable output.
