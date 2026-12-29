package cli

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"kero/internal/client"
	"kero/internal/proto"
)

// prStackCommand runs kero pr stack: a stack of pull requests as it stands
// (pr.stack), its update, the opening of the pull requests of branches
// stacked here, and the linking of ones that go into one another.
func prStackCommand(c *client.Client, args []string) error {
	sub := ""
	if len(args) > 0 {
		switch args[0] {
		case "update", "open", "link":
			sub, args = args[0], args[1:]
		}
	}
	f, err := parse(args, map[string]string{"remote": "remote", "base": "base", "on": "on"},
		map[string]string{"json": "json", "trunk": "trunk", "keep": "keep", "continue": "continue", "abort": "abort", "install": "install", "ready": "ready"})
	if err != nil {
		return err
	}
	pane := current()
	if pane == "" && callerDir() == "" {
		return usageErr("kero pr stack runs in the stack's repository")
	}
	p := proto.PRStackParams{Pane: pane, Dir: callerDir(), Remote: f.vals["remote"]}
	if sub == "open" {
		return prStackOpen(c, f, p)
	}
	var numbers []int
	for _, a := range f.pos {
		n, err := strconv.Atoi(strings.TrimPrefix(a, "#"))
		if err != nil || n <= 0 {
			return usageErr("%q is no pull request's number", a)
		}
		numbers = append(numbers, n)
	}
	if sub == "link" {
		if len(numbers) < 2 {
			return usageErr("kero pr stack link takes the pull requests, the lowest first: kero pr stack link 41 42")
		}
		if err := c.Call("pr.stack.link", proto.PRStackLinkParams{Pane: p.Pane, Dir: p.Dir, Remote: p.Remote, Numbers: numbers}, nil); err != nil {
			return err
		}
		fmt.Printf("%s are a stack\n", numberList(numbers))
		return nil
	}
	switch len(numbers) {
	case 0:
		// The session's own, else, with none, the one of the pane's branch.
		if pane != "" {
			var st proto.State
			if err := c.Call("state", nil, &st); err != nil {
				return err
			}
			if t, err := find(st, pane); err == nil && t.s.PR != nil {
				p.Number = t.s.PR.Number
				if p.Remote == "" {
					p.Remote = t.s.PR.Remote
				}
			}
		}
	case 1:
		p.Number = numbers[0]
	default:
		return usageErr("name one pull request of the stack")
	}
	if sub == "update" {
		return prStackUpdate(c, f, p)
	}
	var s proto.PRStack
	if err := c.Call("pr.stack", p, &s); err != nil {
		return err
	}
	if f.set["json"] {
		return printJSON(s)
	}
	fmt.Print(stackText(s, p.Number))
	return nil
}

func numberList(ns []int) string {
	var out []string
	for _, n := range ns {
		out = append(out, "#"+strconv.Itoa(n))
	}
	return strings.Join(out, ", ")
}

// stackText is a stack from its top down, as the app shows it, each pull
// request with how it stands, number marked; then what the stack needs.
func stackText(s proto.PRStack, number int) string {
	var b strings.Builder
	for i := len(s.Layers) - 1; i >= 0; i-- {
		l := s.Layers[i]
		mark := " "
		if l.Number == number {
			mark = "*"
		}
		state := []string{strings.ToLower(l.State)}
		if l.State == "OPEN" {
			if l.Draft {
				state = append(state, "draft")
			}
			if l.Behind {
				state = append(state, "lacks the newest commit of the one below")
			}
			if l.Stale {
				state = append(state, "GitHub has commits this repository's branch lacks")
			}
			if l.Checks != "" {
				state = append(state, "checks "+l.Checks)
			}
			if l.MergeState != "" {
				state = append(state, "merge state "+strings.ToLower(l.MergeState))
			}
		}
		fmt.Fprintf(&b, "%s #%d %s (%s)\n    %s\n", mark, l.Number, l.Title, l.Head, strings.Join(state, "; "))
		if l.Worktree != "" {
			fmt.Fprintf(&b, "    checked out in %s\n", l.Worktree)
		}
	}
	fmt.Fprintf(&b, "  %s\n", s.Base)
	if len(s.Outdated()) > 0 {
		b.WriteString("The stack needs an update: kero pr stack update\n")
	} else if n := len(s.Mergeable()); n > 0 {
		fmt.Fprintf(&b, "Ready to merge from the bottom up: %d of %d open\n", n, len(s.Open()))
	}
	return b.String()
}

func prStackUpdate(c *client.Client, f *flags, at proto.PRStackParams) error {
	p := proto.PRStackUpdateParams{PRStackParams: at, Trunk: f.set["trunk"], Keep: f.set["keep"], By: at.Pane}
	ops := 0
	for _, op := range []string{"continue", "abort", "install"} {
		if f.set[op] {
			p.Op = op
			ops++
		}
	}
	if ops > 1 {
		return usageErr("kero pr stack update takes one of --continue, --abort and --install")
	}
	if p.Op == "continue" {
		p.Keep = true // a next conflict stays to be resolved as this one did
	}
	var res proto.PRStackUpdated
	if err := c.Call("pr.stack.update", p, &res); err != nil {
		return err
	}
	if f.set["json"] {
		if err := printJSON(res); err != nil {
			return err
		}
	}
	switch cf := res.Conflict; {
	case res.NoTool:
		return errors.New("the update takes gh's stack extension, which isn't installed: ask the user, then run kero pr stack update --install, and update again")
	case cf != nil && cf.Path == "":
		return fmt.Errorf("#%d (%s) conflicts with %s in %s. Nothing was changed or pushed. To resolve it, run kero pr stack update %d --keep", cf.Number, cf.Head, cf.Onto, strings.Join(cf.Files, ", "), cf.Number)
	case cf != nil:
		return fmt.Errorf("#%d (%s) conflicts with %s in %s. Resolve it in %s, git add the files there, then run kero pr stack update --continue; --abort undoes the update", cf.Number, cf.Head, cf.Onto, strings.Join(cf.Files, ", "), cf.Path)
	case f.set["json"]:
	case p.Op == "abort":
		fmt.Println("Undone: every branch is as it was")
	case p.Op == "install":
		fmt.Println("Installed gh's stack extension")
	case len(res.Pushed)+len(res.Moved) == 0:
		fmt.Println("The stack is up to date")
	default:
		if len(res.Pushed) > 0 {
			fmt.Println("Pushed " + strings.Join(res.Pushed, ", "))
		}
		if len(res.Moved) > 0 {
			fmt.Println("Moved here " + strings.Join(res.Moved, ", "))
		}
	}
	return nil
}

// prStackOpen runs kero pr stack open: a pull request of each branch, the
// lowest first, a draft unless --ready, titled by its first commit.
func prStackOpen(c *client.Client, f *flags, at proto.PRStackParams) error {
	if len(f.pos) == 0 {
		return usageErr("kero pr stack open takes the branches, the lowest first: kero pr stack open parser printer")
	}
	p := proto.PRStackOpenParams{Pane: at.Pane, Dir: at.Dir, Remote: at.Remote, Base: f.vals["base"], Draft: !f.set["ready"]}
	switch on := f.vals["on"]; {
	case on != "" && p.Base != "":
		return usageErr("kero pr stack open takes --on or --base, not both")
	case on != "":
		n, err := strconv.Atoi(strings.TrimPrefix(on, "#"))
		if err != nil || n <= 0 {
			return usageErr("--on takes a pull request's number, not %q", on)
		}
		var res proto.PRActionResult
		if err := c.Call("pr.action", proto.PRActionParams{Pane: at.Pane, Dir: at.Dir, Remote: at.Remote, Number: n}, &res); err != nil {
			return err
		}
		if res.State == nil || res.State.State != "OPEN" || res.State.CrossRepo {
			return fmt.Errorf("#%d is no open pull request of the repository's own", n)
		}
		p.Base, p.Below = res.State.Head, []int{n}
	case p.Base == "":
		var l proto.PRList
		if err := c.Call("pr.list", proto.PRListParams{Pane: at.Pane, Dir: at.Dir, Remote: at.Remote}, &l); err != nil {
			return err
		}
		for _, r := range l.Repos {
			if r.Remote == l.Remote {
				p.Base = r.Default
			}
		}
		if p.Base == "" {
			return usageErr("which branch does the lowest go into? give --base")
		}
	}
	if err := c.Call("pr.stack.draft", proto.PRStackDraftParams{Pane: p.Pane, Dir: p.Dir, Remote: p.Remote, Base: p.Base, Branches: f.pos}, &p.PRs); err != nil {
		return err
	}
	for _, d := range p.PRs {
		if d.Commits == 0 {
			return fmt.Errorf("%s has no commits of its own beyond %s", d.Branch, d.Base)
		}
	}
	var res proto.PRStackOpened
	if err := c.Call("pr.stack.open", p, &res); err != nil {
		return err
	}
	if f.set["json"] {
		if err := printJSON(res); err != nil {
			return err
		}
	} else {
		for i, n := range res.Numbers {
			fmt.Printf("#%d %s → %s %s\n", n, p.PRs[i].Branch, p.PRs[i].Base, res.URLs[i])
		}
	}
	if res.Error != "" {
		return errors.New(res.Error)
	}
	return nil
}
