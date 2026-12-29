package git

import (
	"context"
	"errors"
	"slices"
	"strings"
)

// What stacks of branches take: which commits a branch has that others
// lack, whether they are elsewhere in rewritten form, where a branch left
// the one below, and moving and pushing several branches safely.

// stackKey is a branch's git config of the branch it is stacked on, which
// its commits can't tell while it has none of its own.
const stackKey = "keroStackOn"

// SetStackOn keeps that branch is stacked on another, on.
func (r Repo) SetStackOn(ctx context.Context, branch, on string) error {
	_, err := r.write(ctx, "", nil, "config", "branch."+branch+"."+stackKey, on)
	return err
}

// StackOn returns the branch that branch was made to stack on, "" for none.
func (r Repo) StackOn(ctx context.Context, branch string) string {
	out, err := run(ctx, r.Root, nil, "config", "--get", "branch."+branch+"."+stackKey)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// Tip returns the commit rev names, "" when there is none here.
func (r Repo) Tip(ctx context.Context, rev string) string {
	if checkRev(rev) != nil || rev == "" {
		return ""
	}
	out, err := run(ctx, r.Root, nil, "rev-parse", "--verify", "--quiet", rev+"^{commit}")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// Only returns the commits rev has and none of not does, the newest first.
func (r Repo) Only(ctx context.Context, rev string, not ...string) ([]string, error) {
	in := rev + "\n"
	for _, n := range not {
		if n != "" {
			in += "^" + n + "\n"
		}
	}
	out, err := r.input(ctx, in, "rev-list", "--topo-order", "--stdin")
	if err != nil {
		return nil, err
	}
	return strings.Fields(string(out)), nil
}

// PatchIDs returns what each commit changes, as an id that stays the same
// as it is rebased, by the commit: none for a merge, or one with no change.
func (r Repo) PatchIDs(ctx context.Context, commits []string) (map[string]string, error) {
	ids := map[string]string{}
	if len(commits) == 0 {
		return ids, nil
	}
	diff, err := r.input(ctx, strings.Join(commits, "\n")+"\n", "diff-tree", "--stdin", "--root", "-p", "--full-index", "--binary", "--no-ext-diff", "--no-textconv")
	if err != nil {
		return nil, err
	}
	out, err := r.input(ctx, string(diff), "patch-id", "--stable")
	if err != nil {
		return nil, err
	}
	for _, line := range strings.Split(string(out), "\n") {
		if f := strings.Fields(line); len(f) == 2 {
			ids[f[1]] = f[0]
		}
	}
	return ids, nil
}

// Had tells that branch, a local one, once had commit: what it no longer
// has of it, someone here took out.
func (r Repo) Had(ctx context.Context, branch, commit string) bool {
	out, err := run(ctx, r.Root, nil, "reflog", "show", "--format=%H", "-n", "300", "refs/heads/"+branch, "--")
	if err != nil {
		return false
	}
	left, err := r.Only(ctx, commit, strings.Fields(string(out))...)
	return err == nil && len(left) == 0
}

// LeftAt returns the commit where branch left the one it is stacked on:
// the last of its history that was once the tip of one of lower's refs, as
// their reflogs tell, or is one of tips; else where the histories meet.
// The lower branch may have been rewritten since, whose old commits are no
// part of branch's own.
func (r Repo) LeftAt(ctx context.Context, branch string, lower, tips []string) (string, error) {
	best := ""
	better := func(c string) {
		if c != "" && c != best && r.IsAncestor(ctx, c, branch) && (best == "" || r.IsAncestor(ctx, best, c)) {
			best = c
		}
	}
	for _, t := range tips {
		better(t)
	}
	for _, ref := range lower {
		if !r.hasRef(ref) {
			continue
		}
		if out, err := run(ctx, r.Root, nil, "merge-base", "--fork-point", ref, branch); err == nil {
			better(strings.TrimSpace(string(out)))
		}
		if mb, err := r.MergeBase(ctx, ref, branch); err == nil {
			better(mb)
		}
	}
	if best == "" {
		return "", errors.New("the branch has no history in common with the one below")
	}
	return best, nil
}

// MoveBranch moves a local branch from the commit it is at, from, to
// another: in the worktree that has it checked out, at, with its files,
// which git refuses where it would lose changes; else the branch alone.
func (r Repo) MoveBranch(ctx context.Context, branch, from, to, at string) error {
	if at == "" {
		_, err := r.write(ctx, "", nil, "update-ref", "-m", "kero stack update", "refs/heads/"+branch, to, from)
		return err
	}
	w, err := Open(ctx, at)
	if err != nil {
		return err
	}
	if w.Tip(ctx, "HEAD") != from {
		return errors.New(branch + " moved meanwhile")
	}
	_, err = w.write(ctx, "", nil, "reset", "--keep", to)
	return err
}

// PushedRef is a branch to push: To, over From, the commit the remote has
// it at, "" for a branch it hasn't.
type PushedRef struct{ Branch, From, To string }

// PushTogether pushes branches to a remote, all or none, over what it has
// alone where that is still each one's From.
func (r Repo) PushTogether(ctx context.Context, remote string, refs []PushedRef) error {
	if remote == "" || strings.HasPrefix(remote, "-") {
		return errors.New("no remote to push to")
	}
	args := []string{"push", "--atomic"}
	for _, p := range refs {
		args = append(args, "--force-with-lease=refs/heads/"+p.Branch+":"+p.From)
	}
	args = append(args, remote)
	for _, p := range refs {
		args = append(args, p.To+":refs/heads/"+p.Branch)
	}
	_, err := r.write(ctx, "", nil, args...)
	return err
}

// Conflicted returns the files of the worktree that conflict.
func (r Repo) Conflicted(ctx context.Context) ([]string, error) {
	out, err := run(ctx, r.Root, nil, "diff", "--name-only", "--diff-filter=U", "-z")
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(strings.Split(string(out), "\x00"), func(s string) bool { return s == "" }), nil
}

// Unmerged returns the commits of the local branches that trunk hasn't,
// 5000 at most, each with its parents.
func (r Repo) Unmerged(ctx context.Context, trunk string) (map[string][]string, error) {
	if err := checkRev(trunk); err != nil {
		return nil, err
	}
	out, err := run(ctx, r.Root, nil, "rev-list", "--parents", "--max-count=5000", "--branches", "--not", trunk, "--")
	if err != nil {
		return nil, err
	}
	commits := map[string][]string{}
	for _, line := range strings.Split(string(out), "\n") {
		if f := strings.Fields(line); len(f) > 0 {
			commits[f[0]] = f[1:]
		}
	}
	return commits, nil
}

// PushNew pushes local branches to a remote's of their names, all or none,
// and has each follow it: over nothing the remote has that they lack.
func (r Repo) PushNew(ctx context.Context, remote string, refs []PushedRef) error {
	if remote == "" || strings.HasPrefix(remote, "-") {
		return errors.New("no remote to push to")
	}
	args := []string{"push", "--atomic", "--set-upstream", remote}
	for _, p := range refs {
		args = append(args, "refs/heads/"+p.Branch+":refs/heads/"+p.Branch)
	}
	_, err := r.write(ctx, "", nil, args...)
	return err
}

// SetBranch makes a branch no worktree has at rev, or moves it there.
func (r Repo) SetBranch(ctx context.Context, name, rev string) error {
	if err := checkRev(rev); err != nil {
		return err
	}
	_, err := r.write(ctx, "", nil, "update-ref", "refs/heads/"+name, rev)
	return err
}

// FetchCommits fetches commits by their hashes, which GitHub gives of any
// it still has, and src into dst, as FetchRef does.
func (r Repo) FetchCommits(ctx context.Context, remote string, commits []string, src, dst string) error {
	args := []string{"fetch", "--no-tags", "--no-auto-gc", "--no-write-fetch-head", remote, "+" + src + ":" + dst}
	for _, s := range append([]string{remote, src, dst}, commits...) {
		if err := checkRev(s); err != nil {
			return err
		}
	}
	_, err := r.write(ctx, "", nil, append(args, commits...)...)
	return err
}
