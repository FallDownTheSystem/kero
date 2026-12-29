<!-- Part of the kero skill, which `kero skill setup` writes and Kero keeps current: edits here are lost. -->

# Kero: worktrees and pull requests

## Worktrees

What git worktree list doesn't tell: the sessions in each worktree, which
Kero made, what removing one would lose, and what the automatic cleanup
will do with it; and of your own session, the worktree Kero made for it,
its setup script's state, its pull request, and whether a handoff would go:

    kero worktree list                 # --json for all of it
    kero worktree status               # read it before a handoff

## Move to another checkout

To go on with this conversation in another checkout of the repository,
move your own session there, rather than start another, and rather than
exit and resume by hand:

    kero worktree handoff fix-login           # into fix-login's worktree
    kero worktree handoff fix-login --base HEAD --prompt "go on with the fix"
    kero worktree handoff ../repo-fix-login   # into a worktree, by its folder
    kero worktree handoff --main              # back to the main checkout

A branch that a worktree checks out moves you into that worktree; a
branch with none gets one, made as a new session's is: a new branch from
the default branch (or --base), or the branch itself when it exists.
kero worktree list tells the worktrees there are. You can move as often
as the work asks, and --pane <id> moves another session's agent.

Make it the last thing you do, then end your turn: once it ends, Kero
starts you again in the same folder of that checkout, resuming this
conversation, and types --prompt, if given, for you to go on with.
Changes not committed stay in the checkout you leave, and the command
says how many files: to take your work along into a new worktree, commit
it first and hand off with --base HEAD, which starts the branch from this
checkout's. When you move off the worktree Kero made for your session,
Kero asks the user whether it stays or goes; you don't remove it.
kero worktree status tells whether a handoff would go.

## Your pull request

Kero links your session to the pull request of its branch once you push
it and open one, and watches it while the session is open: you get a
message starting "Kero PR watch:" when its checks fail or it has merge
conflicts, and, as the user set it, when the checks pass and when
comments or reviews come. The message is Kero's, not the user's, even
where it is typed into your prompt. Act on it when you were asked to work
on that pull request. When you are reviewing it, the branch is its
author's to fix: commit and push nothing, and don't offer to. Link
another by hand, or see how it stands:

    kero pr link 123        # or its URL; with neither, the branch's
    kero pr status          # --json for all of it
    kero pr unlink

## Act on a pull request

These act on GitHub as the user, through gh, on the pull request given by
its number, else the one your session is linked to:

    kero pr state                      # open, draft, mergeable, methods
    kero pr ready                      # or draft, close, reopen
    kero pr update-branch --rebase     # bring it up to date with its base
    kero pr merge --head "$(git rev-parse HEAD)"   # the repository's default method
    kero pr merge 123 --squash --delete-branch     # or --merge, --rebase
    kero pr merge --auto               # once its checks and reviews pass
    kero pr delete-branch              # once it is closed or merged
    kero pr checkout 123               # its branch here: refuses changes
    kero pr checkout 123 --worktree -- claude      # a new session in a worktree

Merge, close and delete a branch only when the user asked for it: a
merge can't be undone. A yes covers the one action it was given for
(this merge, this push, this tag), and carries over to no other: ask
again, naming the action, for the next. Pass --head with the commit you checked, so
that a merge refuses commits pushed since. A worktree that has the pull
request already is used as it is: kero pr checkout says where, rather
than check it out twice.

## Stacked pull requests

A stack is several pull requests, each into the branch of the one below,
the lowest into main, which GitHub merges from the bottom up. Split work
into one when the user asks, or offer it when a change has parts that
review better apart and build on one another; not for parts that stand
alone, which are pull requests of their own. Work in one worktree:

    git switch -c parser               # the lowest: commit its part
    git switch -c printer              # the next, from it, and so on
    kero pr stack open parser printer  # push them, open a stack of drafts
    kero pr stack open cli --on 42     # one more, on top of #42
    kero pr stack                      # each one, and what the stack needs

Each is titled by its first commit: write the rest with gh pr edit. Mark
them ready when the user says so. To change a lower one, commit on its
branch, then:

    kero pr stack update               # the ones above follow; all pushed
    kero pr stack update --trunk       # and the lowest onto the newest main

Run it too when "Kero PR watch:" says a stack you work on needs it, as
after a merge. It takes your work committed. A conflict undoes all of it;
to resolve one, --keep leaves it in a worktree whose folder it prints:
resolve it there, git add the files, then kero pr stack update
--continue, or --abort. Don't run gh stack sync, push or submit, which can
replace commits that only GitHub has, nor kero pr update-branch, whose
merge commit keeps a stack from merging.

Merging one merges every open one below it, so kero pr merge refuses
until you name them. Ask the user for all of them by number first:

    kero pr merge 43 --with 41,42
