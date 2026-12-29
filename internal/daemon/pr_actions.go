package daemon

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"kero/internal/github"
	"kero/internal/proto"
	"kero/internal/settings"
)

// A pull request's actions, as its page and the list offer them: merging
// it, marking it ready or a draft, closing or reopening it, deleting or
// updating its branch, auto-merge, reverting it and approving a fork's
// workflow runs, with gh as the user signed in to it; and what they
// depend on, read after each.

// prAction does p.Op to a pull request, or, with none, reads what its
// actions depend on.
func (d *Daemon) prAction(p proto.PRActionParams) (proto.PRActionResult, error) {
	// A stack's merge runs in GitHub's own time.
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	var res proto.PRActionResult
	if p.Number <= 0 {
		return res, errors.New("which pull request? give its number")
	}
	t, err := d.reviewTargetOf(ctx, proto.PRReviewParams{Pane: p.Pane, Dir: p.Dir, Remote: p.Remote, Number: p.Number})
	if err != nil {
		return res, err
	}
	dir, repo, n := t.r.Root, t.repo, p.Number
	var stack *github.Stack
	switch p.Op {
	case proto.PRActMerge, proto.PRActAutoMerge, proto.PRActUpdateBranch:
		if stack, err = github.StackOf(ctx, dir, repo, n); err != nil {
			return res, err
		}
	}
	switch p.Op {
	case proto.PRActState:
	case proto.PRActMerge, proto.PRActAutoMerge:
		if stack != nil {
			if err := stackMerge(*stack, p); err != nil {
				return res, err
			}
		}
		if p.Method == "" {
			// kero pr merge names none: the repository's default, as the
			// app's Merge takes it.
			var a github.Actions
			if a, err = github.ActionsOf(ctx, dir, repo, n); err != nil {
				return res, err
			}
			p.Method = github.DefaultMethod(settings.Load().Reviews[strings.ToLower(t.slug)].MergeMethod, a.Methods)
		}
		m := github.Merge{Method: p.Method, Auto: p.Op == proto.PRActAutoMerge, DeleteBranch: p.DeleteBranch, Head: p.Head}
		if stack == nil {
			err = github.MergePR(ctx, dir, repo, n, m)
			break
		}
		if res.Queued, err = github.MergeStack(ctx, dir, repo, n, m); err == nil && p.DeleteBranch {
			if res.Queued {
				res.Note = "the branches stay until the merge queue is done"
			} else {
				res.Note = d.deleteMerged(ctx, dir, repo, *stack, n)
			}
		}
	case proto.PRActDisableAutoMerge:
		err = github.DisableAutoMerge(ctx, dir, repo, n)
	case proto.PRActReady, proto.PRActDraft:
		err = github.Ready(ctx, dir, repo, n, p.Op == proto.PRActDraft)
	case proto.PRActClose, proto.PRActReopen:
		err = github.Close(ctx, dir, repo, n, p.Op == proto.PRActReopen)
	case proto.PRActUpdateBranch:
		if stack != nil {
			// A merge commit in it would keep the stack from merging.
			return res, fmt.Errorf("#%d is in a stack: update all of it, with kero pr stack update", n)
		}
		err = github.UpdateBranch(ctx, dir, repo, n, p.Method == github.MethodRebase)
	case proto.PRActDeleteBranch, proto.PRActRevert, proto.PRActApproveRuns:
		// These act on the pull request as GitHub has it now: its id, its
		// branch as it is, the runs that still wait.
		var a github.Actions
		if a, err = github.ActionsOf(ctx, dir, repo, n); err != nil {
			return res, err
		}
		switch p.Op {
		case proto.PRActDeleteBranch:
			err = github.DeleteBranch(ctx, dir, repo, a)
		case proto.PRActRevert:
			if a.State != "MERGED" {
				return res, errors.New("only a merged pull request can be reverted")
			}
			res.URL, err = github.Revert(ctx, dir, repo, a.ID)
		default:
			if p.Head != "" && a.HeadOID != p.Head {
				return res, errors.New("the pull request has new commits since: look at them before approving its runs")
			}
			res.Approved, err = github.ApproveRuns(ctx, dir, repo, a.PendingRuns)
		}
	default:
		return res, fmt.Errorf("no pull request action %q", p.Op)
	}
	if err != nil {
		return res, err
	}
	// What the actions depend on now, which the page shows at once. An
	// action done whose state can't be read is done all the same.
	stacked := make(chan *proto.PRStack, 1)
	go func() {
		// Without it, the page shows the pull request as one alone.
		s, err := github.StackOf(ctx, dir, repo, n)
		if err != nil || s == nil {
			stacked <- nil
			return
		}
		ps := protoStack(ctx, t.r, t.remote, *s, d.branchesOnly(ctx, t.r))
		stacked <- &ps
	}()
	a, err := github.ActionsOf(ctx, dir, repo, n)
	if err != nil {
		if p.Op == proto.PRActState {
			return res, err
		}
		return res, nil
	}
	res.State = &proto.PRActions{State: a.State, Draft: a.Draft, Head: a.Head, HeadOID: a.HeadOID, Base: a.Base, CrossRepo: a.CrossRepo,
		HeadExists: a.HeadExists, Mergeable: a.Mergeable, MergeState: a.MergeState, AutoMerge: a.AutoMerge,
		Methods: append([]string{}, a.Methods...), AutoMergeAllowed: a.AutoMergeAllowed, DeleteOnMerge: a.DeleteOnMerge,
		CanWrite: a.CanWrite, CanUpdate: a.CanUpdate, CanUpdateBranch: a.CanUpdateBranch, CanDeleteBranch: a.CanDeleteBranch,
		PendingRuns: len(a.PendingRuns), Stack: <-stacked}
	return res, nil
}

// stackMerge refuses a merge of a pull request in s that doesn't name what
// it takes with it: whoever asked for one may not know of the others.
func stackMerge(s github.Stack, p proto.PRActionParams) error {
	if p.Op == proto.PRActAutoMerge {
		return errors.New("kero doesn't turn auto-merge on for a stack: do it on GitHub")
	}
	takes := s.UpTo(p.Number)
	if len(takes) == 0 {
		return fmt.Errorf("#%d isn't open", p.Number)
	}
	var below []int
	var names, flags []string
	for _, l := range takes {
		if l.Behind {
			return fmt.Errorf("#%d lacks the newest commit of the one below it: update the stack first, with kero pr stack update", l.Number)
		}
		if l.Number != p.Number {
			below = append(below, l.Number)
			names = append(names, fmt.Sprintf("#%d %q", l.Number, l.Title))
			flags = append(flags, fmt.Sprint(l.Number))
		}
	}
	with := slices.Clone(p.With)
	slices.Sort(with)
	if slices.Equal(with, slices.Sorted(slices.Values(below))) {
		return nil
	}
	if len(below) == 0 {
		return fmt.Errorf("#%d has no open pull request below it: it merges alone", p.Number)
	}
	return fmt.Errorf("merging #%d also merges what is below it in the stack: %s. To merge them all, name them: --with %s", p.Number, strings.Join(names, ", "), strings.Join(flags, ","))
}

// retargetWait is how long GitHub has, after a merge, to have the pull
// request above go into the base, before its old base's branch can go.
const retargetWait = 90 * time.Second

// deleteMerged deletes the branches of the pull requests of s merged with
// number, and returns what kept it from that, "" for nothing: once GitHub
// has the one above off them, as deleting its base would close it.
func (d *Daemon) deleteMerged(ctx context.Context, dir string, repo github.Repo, s github.Stack, number int) string {
	merged := s.UpTo(number)
	if open := s.Open(); len(open) > len(merged) {
		above, heads := open[len(merged)].Number, map[string]bool{}
		for _, l := range merged {
			heads[l.Head] = true
		}
		for end := time.Now().Add(retargetWait); ; {
			a, err := github.ActionsOf(ctx, dir, repo, above)
			if err == nil && a.State == "OPEN" && !heads[a.Base] {
				break
			}
			if time.Now().After(end) || ctx.Err() != nil {
				return fmt.Sprintf("the branches stay: GitHub still has #%d on them", above)
			}
			time.Sleep(3 * time.Second)
		}
	}
	var kept []string
	for _, l := range merged {
		a, err := github.ActionsOf(ctx, dir, repo, l.Number)
		if err == nil {
			err = github.DeleteBranch(ctx, dir, repo, a)
		}
		if err != nil {
			kept = append(kept, fmt.Sprintf("%s stays: %v", l.Head, err))
		}
	}
	return strings.Join(kept, "; ")
}
