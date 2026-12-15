package cli

import (
	"cmp"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"kero/internal/client"
	"kero/internal/proto"
)

// worktreeCommand runs kero worktree: handoff moves the session it runs
// in, or --pane's, with its agent's conversation, to another checkout of
// its repository, a worktree, new or there already, or the main checkout;
// list and status tell of the repository's worktrees, and of the
// session's.
func worktreeCommand(c *client.Client, args []string) error {
	if len(args) > 0 {
		switch args[0] {
		case "list":
			return worktreeListCommand(c, args[1:])
		case "status":
			return worktreeStatusCommand(c, args[1:])
		case "create", "new":
			return worktreeCreate(c, args[1:])
		case "remove", "rm":
			return worktreeRemove(c, args[1:])
		case "cleanup":
			return worktreeCleanup(c, args[1:])
		case "prune":
			return worktreePrune(c, args[1:])
		}
	}
	if len(args) == 0 || args[0] != "handoff" {
		return usageErr("kero worktree list|status|create|remove|cleanup|prune|handoff (see kero help)")
	}
	f, err := parse(args[1:], map[string]string{"base": "base", "prompt": "prompt", "p": "prompt", "pane": "pane"}, map[string]string{"json": "json", "main": "main"})
	if err != nil {
		return err
	}
	if len(f.pos) > 1 || (len(f.pos) == 1) == f.set["main"] {
		return usageErr("kero worktree handoff <branch|worktree folder>, or --main: name the branch to move to, as fix-login, which gets a worktree when it has none, or move to the main checkout")
	}
	pane := cmp.Or(f.vals["pane"], current())
	if pane == "" {
		return usageErr("kero worktree handoff runs in an agent's pane of Kero, or names one with --pane")
	}
	to := ""
	if !f.set["main"] {
		to = f.pos[0]
		// A folder, as ../repo-fix or .kero/worktrees/fix: a checkout's,
		// which has a .git, as a folder that a branch feature/login shares
		// its name with has none.
		if strings.ContainsAny(to, `/\`) || strings.HasPrefix(to, "~") {
			dir := hereFile(to, onHost)
			if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
				to = dir
			}
		}
	}
	prompt := f.vals["prompt"]
	if prompt == "-" {
		b, err := io.ReadAll(os.Stdin)
		if err != nil {
			return err
		}
		prompt = string(b)
	}
	var res proto.HandoffResult
	if err := c.Call("worktree.handoff", proto.HandoffParams{Pane: pane, Branch: to, Main: f.set["main"], Base: f.vals["base"], Prompt: strings.TrimSpace(prompt)}, &res); err != nil {
		return err
	}
	if f.set["json"] {
		return printJSON(res)
	}
	branch := cmp.Or(res.Branch, "no branch")
	// A kerod from before a session could move to a checkout that is
	// there tells no From, and made every worktree it answers with.
	res.Made = res.Made || res.From == ""
	switch {
	case res.Made && res.Base != "":
		fmt.Printf("Made the worktree %s, on the new branch %s from %s.\n", res.Path, branch, res.Base)
	case res.Made:
		fmt.Printf("Made the worktree %s, on the branch %s.\n", res.Path, branch)
	case res.ToMain:
		fmt.Printf("The main checkout is %s, on %s.\n", res.Path, branch)
	default:
		fmt.Printf("The worktree %s is there already, on %s.\n", res.Path, branch)
	}
	if len(res.Others) > 0 {
		fmt.Printf("Other sessions work in it too: %s.\n", strings.Join(res.Others, ", "))
	}
	// Told to the pane that moves, or of it.
	own := f.vals["pane"] == "" || f.vals["pane"] == current()
	if own {
		fmt.Printf("This session moves there once this turn ends: the agent starts again in %s, resuming this conversation.\n", res.Dir)
	} else {
		fmt.Printf("Pane %s moves there once its agent's turn ends: the agent starts again in %s, resuming its conversation.\n", res.Pane, res.Dir)
	}
	then := "waits for the user"
	if strings.TrimSpace(prompt) != "" {
		then = "goes on with the prompt given"
	}
	if own {
		fmt.Printf("It then %s. End your turn now.\n", then)
	} else {
		fmt.Printf("It then %s.\n", then)
	}
	switch {
	case res.Stay == 1:
		fmt.Printf("1 file changed and not committed stays in %s.\n", res.From)
	case res.Stay > 1:
		fmt.Printf("%d files changed and not committed stay in %s.\n", res.Stay, res.From)
	}
	if res.Left {
		fmt.Printf("%s was this session's own worktree: Kero asks the user whether it stays or goes.\n", res.From)
	}
	return nil
}
