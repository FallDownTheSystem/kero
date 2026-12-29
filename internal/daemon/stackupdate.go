package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"kero/internal/git"
	"kero/internal/github"
	"kero/internal/proto"
	"kero/internal/settings"
)

// Updating a stack (pr.stack.update): its local branches level with
// GitHub, each back on the one below, and pushed together. gh stack moves
// the commits, but on throwaway branches in a worktree of their own: the
// user's branches and files change last, once the push went through, so a
// conflict or a failure leaves them as they were. gh stack's own sync and
// push replace what GitHub has with what is here, whatever that is
// (github/gh-stack#380): kerod first works out, branch by branch, which
// side has all the work, and stops where neither does.

const (
	// updatePrefix starts the names of an update's throwaway branches.
	updatePrefix  = "kero-update/"
	updateTimeout = 10 * time.Minute
)

// stackUpdate is an update under way, kept in the repository's git
// directory while it waits on a conflict to be resolved.
type stackUpdate struct {
	Slug     string        `json:"slug"`
	Remote   string        `json:"remote"`
	Base     string        `json:"base"`
	Trunk    string        `json:"trunk"` // the base's commit
	Layers   []updateLayer `json:"layers"`
	Worktree string        `json:"worktree,omitempty"` // of the throwaway branches
	At       int           `json:"at"`                 // the layer that conflicts
}

// updateLayer is an open pull request's branch in an update: where GitHub
// has it, and where it is here, Local, checked out in Path, "" for not
// here; Start, the side that has all of its work; Left, where Start left
// the layer below; To, where it goes.
type updateLayer struct {
	Number int    `json:"number"`
	Head   string `json:"head"`
	GitHub string `json:"github"`
	Local  string `json:"local,omitempty"`
	Path   string `json:"path,omitempty"`
	Start  string `json:"start"`
	Left   string `json:"left"`
	To     string `json:"to"`
}

func updateFile(r git.Repo) string { return filepath.Join(r.Common, "kero-stack-update.json") }

func (d *Daemon) prStackUpdate(p proto.PRStackUpdateParams) (proto.PRStackUpdated, error) {
	ctx, cancel := context.WithTimeout(context.Background(), updateTimeout)
	defer cancel()
	var none proto.PRStackUpdated
	switch p.Op {
	case "", "continue", "abort":
	case "install":
		return none, github.InstallStackTool(ctx)
	default:
		return none, fmt.Errorf("no stack update %q", p.Op)
	}
	if p.Op == "" {
		t, s, err := d.stackTarget(ctx, p.PRStackParams)
		if err != nil {
			return none, err
		}
		unlock, err := lockRepo(ctx, t.r.Common)
		if err != nil {
			return none, err
		}
		defer unlock()
		return d.updateStack(ctx, t.r, t.remote, t.repo, *s, p)
	}
	// An update left at a conflict is the repository's, whatever pull
	// request it is asked by.
	t, err := d.reviewTargetIn(ctx, p.Dir, p.Pane, "", p.Remote, 0)
	if err != nil {
		return none, err
	}
	unlock, err := lockRepo(ctx, t.r.Common)
	if err != nil {
		return none, err
	}
	defer unlock()
	b, err := os.ReadFile(updateFile(t.r))
	if errors.Is(err, os.ErrNotExist) {
		return none, errors.New("no stack update waits on a conflict here")
	}
	if err != nil {
		return none, err
	}
	var u stackUpdate
	if err := json.Unmarshal(b, &u); err != nil {
		return none, fmt.Errorf("the stack update under way: %w", err)
	}
	repo, ok := github.ParseSlug(u.Slug)
	if !ok {
		return none, fmt.Errorf("the stack update under way is of %q", u.Slug)
	}
	if p.Op == "abort" {
		return none, d.endUpdate(ctx, t.r, repo, &u, true)
	}
	err = github.StackTool(ctx, u.Worktree, repo, "rebase", "--continue")
	if errors.Is(err, github.ErrStackConflict) {
		return d.stackConflict(ctx, t.r, repo, &u, true)
	}
	if err != nil {
		return none, err
	}
	if err := d.restacked(ctx, t.r, repo, &u); err != nil {
		return none, err
	}
	return d.restack(ctx, t.r, repo, &u, u.At+1, p)
}

// updateStack starts an update of s.
func (d *Daemon) updateStack(ctx context.Context, r git.Repo, remote string, repo github.Repo, s github.Stack, p proto.PRStackUpdateParams) (proto.PRStackUpdated, error) {
	var none proto.PRStackUpdated
	if _, err := os.Stat(updateFile(r)); err == nil {
		return none, errors.New("an update of a stack waits on a conflict in this repository: resolve it and run kero pr stack update --continue, or --abort")
	}
	if path := updatePath(r); path != "" && taken(path) {
		// Left as kerod ended in the middle of one: gh stack's record of it
		// goes first, which would keep it from another.
		github.StackTool(ctx, path, repo, "rebase", "--abort")
		github.StackTool(ctx, path, repo, "unstack", "--local")
	}
	d.clearUpdate(ctx, r)
	u := stackUpdate{Slug: repo.Slug(), Remote: remote, Base: s.Base}
	merged, err := u.read(ctx, r, s)
	if err != nil {
		return none, err
	}
	bottom := s.Open()[0]
	u.place(ctx, r, merged, p.Trunk || bottom.MergeState == "DIRTY" || bottom.MergeState == "BEHIND")
	if err := d.canUpdate(ctx, &u, p.By); err != nil {
		return none, err
	}
	return d.restack(ctx, r, repo, &u, 0, p)
}

// read fetches the stack's branches and works out where each starts from.
// It returns the last commits of the pull requests that merged.
func (u *stackUpdate) read(ctx context.Context, r git.Repo, s github.Stack) (merged []string, err error) {
	open := s.Open()
	if len(open) == 0 {
		return nil, errors.New("the stack has no open pull request")
	}
	remoteRef := func(b string) string { return "refs/remotes/" + u.Remote + "/" + b }
	refs := [][2]string{{"refs/heads/" + u.Base, remoteRef(u.Base)}}
	for _, l := range open {
		refs = append(refs, [2]string{"refs/heads/" + l.Head, remoteRef(l.Head)})
	}
	for _, l := range s.Layers {
		if l.State != "MERGED" {
			continue
		}
		if r.Tip(ctx, l.HeadOID) == "" {
			refs = append(refs, [2]string{fmt.Sprintf("refs/pull/%d/head", l.Number), remoteRef(fmt.Sprintf("pr-%d", l.Number))})
		}
		merged = append(merged, l.HeadOID)
	}
	if err := r.FetchRefs(ctx, u.Remote, refs); err != nil {
		return nil, err
	}
	merged = slices.DeleteFunc(merged, func(oid string) bool { return r.Tip(ctx, oid) == "" })
	if u.Trunk = r.Tip(ctx, remoteRef(u.Base)); u.Trunk == "" {
		return nil, fmt.Errorf("no %s/%s", u.Remote, u.Base)
	}
	cos, err := r.Checkouts(ctx)
	if err != nil {
		return nil, err
	}
	// What is no layer's own work: the base's, and what merged.
	not := append([]string{u.Trunk}, merged...)
	for _, l := range open {
		ul := updateLayer{Number: l.Number, Head: l.Head, GitHub: r.Tip(ctx, remoteRef(l.Head))}
		if r.HasBranch(l.Head) {
			// One of the name that pushes elsewhere is another's.
			if remote, name, err := r.PushRemote(ctx, l.Head); err == nil && remote == u.Remote && name == l.Head {
				ul.Local = r.Tip(ctx, "refs/heads/"+l.Head)
				if i := slices.IndexFunc(cos, func(co git.Checkout) bool { return co.Branch == l.Head && !co.Prunable }); i >= 0 {
					ul.Path = cos[i].Path
				}
			}
		}
		if ul.Start, err = startOf(ctx, r, ul, not); err != nil {
			return nil, err
		}
		u.Layers = append(u.Layers, ul)
		not = append(not, ul.GitHub, ul.Local)
	}
	return merged, nil
}

// startOf returns the side of a layer that has all of its work: GitHub's,
// or the branch here. A side has what the other does when it has its
// commits, or, as after a rebase, others of the same changes, or when the
// branch here had them, and was rewritten since on purpose. With commits
// on both sides that the other lacks, neither does.
func startOf(ctx context.Context, r git.Repo, l updateLayer, not []string) (string, error) {
	switch {
	case l.Local == "" || l.Local == l.GitHub || r.IsAncestor(ctx, l.Local, l.GitHub):
		return l.GitHub, nil
	case r.IsAncestor(ctx, l.GitHub, l.Local):
		return l.Local, nil
	}
	// lacks are the commits of a that b has in no form, but not's.
	lacks := func(a, b string) ([]string, error) {
		mine, err := r.Only(ctx, a, append([]string{b}, not...)...)
		if err != nil {
			return nil, err
		}
		theirs, err := r.Only(ctx, b, a)
		if err != nil {
			return nil, err
		}
		ids, err := r.PatchIDs(ctx, append(slices.Clone(mine), theirs...))
		if err != nil {
			return nil, err
		}
		have := map[string]bool{}
		for _, c := range theirs {
			if ids[c] != "" {
				have[ids[c]] = true
			}
		}
		return slices.DeleteFunc(mine, func(c string) bool { return have[ids[c]] }), nil
	}
	here, err := lacks(l.Local, l.GitHub)
	if err != nil {
		return "", err
	}
	if len(here) == 0 {
		return l.GitHub, nil
	}
	if r.Had(ctx, l.Head, l.GitHub) {
		return l.Local, nil
	}
	there, err := lacks(l.GitHub, l.Local)
	if err != nil {
		return "", err
	}
	if len(there) == 0 {
		return l.Local, nil
	}
	var said []string
	for _, c := range there[:min(len(there), 3)] {
		subject := ""
		if info, err := r.Show(ctx, c); err == nil {
			subject, _, _ = strings.Cut(strings.TrimSpace(info.Message), "\n")
		}
		said = append(said, fmt.Sprintf("%s %q", c[:min(len(c), 7)], subject))
	}
	if n := len(there) - len(said); n > 0 {
		said = append(said, fmt.Sprintf("%d more", n))
	}
	return "", fmt.Errorf("GitHub has commits of %s that yours lacks, and yours has others: %s. Bring them into %s first, as with git pull --rebase; nothing was changed", l.Head, strings.Join(said, ", "), l.Head)
}

// place works out which layers go back on the one below: each that lacks
// what that one has now, and so every one above. The lowest goes on the
// base as it is now when trunk is set, or when it still has the commits
// of a pull request that merged.
func (u *stackUpdate) place(ctx context.Context, r git.Repo, merged []string, trunk bool) {
	below, moves := u.Trunk, false
	for i := range u.Layers {
		l := &u.Layers[i]
		l.To = l.Start
		if i == 0 {
			var tips []string
			for _, m := range merged {
				if r.IsAncestor(ctx, m, l.Start) && !r.IsAncestor(ctx, m, u.Trunk) {
					tips = append(tips, m)
				}
			}
			if trunk || len(tips) > 0 {
				moves = !r.IsAncestor(ctx, below, l.Start)
			}
			l.Left, _ = r.LeftAt(ctx, l.Start, []string{"refs/remotes/" + u.Remote + "/" + u.Base}, tips)
		} else {
			b := u.Layers[i-1]
			moves = moves || !r.IsAncestor(ctx, below, l.Start)
			l.Left, _ = r.LeftAt(ctx, l.Start, []string{"refs/heads/" + b.Head, "refs/remotes/" + u.Remote + "/" + b.Head}, []string{b.Start, b.GitHub, b.Local})
		}
		if moves {
			l.To = ""
		}
		below = l.Start
	}
}

// canUpdate refuses an update that would change files in a worktree with
// changes of its own, or under an agent at work, but the one that asks.
func (d *Daemon) canUpdate(ctx context.Context, u *stackUpdate, by string) error {
	for _, l := range u.Layers {
		if l.Path == "" || l.To == l.Local {
			continue
		}
		w, err := git.Open(ctx, l.Path)
		if err != nil {
			return err
		}
		st, err := w.Status(ctx)
		if err != nil {
			return err
		}
		at := proto.ShortDir(l.Path)
		switch {
		case st.State != "":
			return fmt.Errorf("a %s is in progress in %s, which has %s checked out: finish or abort it first", st.State, at, l.Head)
		case st.Files > 0:
			return fmt.Errorf("%s, which has %s checked out, has uncommitted changes: commit or stash them first", at, l.Head)
		}
		if agent := d.agentAtWork(l.Path, by); agent != "" {
			return fmt.Errorf("%s is at work in %s, which has %s checked out: update once it is done", agent, at, l.Head)
		}
	}
	return nil
}

// agentAtWork names an agent that works in the worktree at path, but the
// one of pane by; "" for none.
func (d *Daemon) agentAtWork(path, by string) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, pn := range d.panes {
		pn.mu.Lock()
		in := pn.info.Agent != "" && pn.info.Status == proto.Working && pn.info.ID != by && pn.info.Git != nil && samePath(pn.info.Git.Root, path)
		name := pn.info.Agent
		pn.mu.Unlock()
		if in {
			return name
		}
	}
	return ""
}

// The throwaway branches: gh stack is given a stack of two, the layer
// below and the one to put back on it.
const (
	updateBase = updatePrefix + "base"
	updateLow  = updatePrefix + "below"
	updateUp   = updatePrefix + "layer"
)

// restack puts the layers from on back on the one below, then pushes.
func (d *Daemon) restack(ctx context.Context, r git.Repo, repo github.Repo, u *stackUpdate, from int, p proto.PRStackUpdateParams) (proto.PRStackUpdated, error) {
	var none proto.PRStackUpdated
	fail := func(err error) (proto.PRStackUpdated, error) {
		if err := d.endUpdate(context.WithoutCancel(ctx), r, repo, u, false); err != nil {
			d.log.Printf("ending the update of a stack: %v", err)
		}
		return none, err
	}
	for i := from; i < len(u.Layers); i++ {
		l := &u.Layers[i]
		if l.To != "" {
			continue
		}
		if u.Worktree == "" && !github.HasStackTool(ctx) {
			none.NoTool = true
			return none, nil
		}
		below := u.Trunk
		if i > 0 {
			below = u.Layers[i-1].To
		}
		if l.Left == "" {
			return fail(fmt.Errorf("%s has no history in common with what it goes on", l.Head))
		}
		u.At = i
		// The stack is told where the layer left the one below by having that
		// one there as it is made, then moved: only the commits since go on.
		for _, b := range [][2]string{{updateBase, l.Left}, {updateLow, l.Left}} {
			if err := r.SetBranch(ctx, b[0], b[1]); err != nil {
				return fail(err)
			}
		}
		if err := d.updateWorktree(ctx, r, u, l.Start); err != nil {
			return fail(err)
		}
		if err := github.StackTool(ctx, u.Worktree, repo, "init", "--base", updateBase, updateLow, updateUp); err != nil {
			return fail(err)
		}
		if err := r.SetBranch(ctx, updateLow, below); err != nil {
			return fail(err)
		}
		err := github.StackTool(ctx, u.Worktree, repo, "rebase", "--no-trunk")
		if errors.Is(err, github.ErrStackConflict) {
			return d.stackConflict(ctx, r, repo, u, p.Keep)
		}
		if err != nil {
			return fail(err)
		}
		if err := d.restacked(ctx, r, repo, u); err != nil {
			return fail(err)
		}
	}
	res, err := d.publish(ctx, r, u, p.By)
	if err != nil {
		return fail(err)
	}
	if err := d.endUpdate(ctx, r, repo, u, false); err != nil {
		d.log.Printf("ending the update of a stack: %v", err)
	}
	d.prw.poke()
	return res, nil
}

// updatePath is the folder of an update's worktree, "" in a repository
// with no main checkout.
func updatePath(r git.Repo) string {
	if r.Main() == "" {
		return ""
	}
	return worktreePath(r.Main(), updateUp, settings.Load().WorktreeDir)
}

// updateWorktree has the update's worktree on the layer to move, at start.
func (d *Daemon) updateWorktree(ctx context.Context, r git.Repo, u *stackUpdate, start string) error {
	if u.Worktree != "" {
		w, err := git.Open(ctx, u.Worktree)
		if err != nil {
			return err
		}
		return w.Reset(ctx, start, "hard")
	}
	main, path := r.Main(), updatePath(r)
	if main == "" {
		return errors.New("kero updates stacks in a repository with a main checkout, not a bare one's")
	}
	if taken(path) {
		return fmt.Errorf("%s is there already: remove it first", proto.ShortDir(path))
	}
	if proto.Within(path, main) {
		if err := r.Exclude("/" + strings.SplitN(worktreeDir, "/", 2)[0] + "/"); err != nil {
			d.log.Printf("excluding %s: %v", worktreeDir, err)
		}
	}
	if err := r.AddWorktree(ctx, path, updateUp, start); err != nil {
		return err
	}
	u.Worktree = path
	return nil
}

// restacked takes the layer gh stack put back for the update's, and has gh
// stack forget the pair.
func (d *Daemon) restacked(ctx context.Context, r git.Repo, repo github.Repo, u *stackUpdate) error {
	to := r.Tip(ctx, "refs/heads/"+updateUp)
	below := u.Trunk
	if u.At > 0 {
		below = u.Layers[u.At-1].To
	}
	if to == "" || !r.IsAncestor(ctx, below, to) {
		return fmt.Errorf("gh stack left %s off the one below", u.Layers[u.At].Head)
	}
	u.Layers[u.At].To = to
	return github.StackTool(ctx, u.Worktree, repo, "unstack", "--local")
}

// stackConflict tells of the conflict gh stack stopped at: undone, or with
// keep left in the update's worktree for continue to go on from.
func (d *Daemon) stackConflict(ctx context.Context, r git.Repo, repo github.Repo, u *stackUpdate, keep bool) (proto.PRStackUpdated, error) {
	l := u.Layers[u.At]
	c := &proto.PRStackConflict{Number: l.Number, Head: l.Head, Onto: u.Base, Files: []string{}}
	if u.At > 0 {
		c.Onto = u.Layers[u.At-1].Head
	}
	if w, err := git.Open(ctx, u.Worktree); err == nil {
		if files, err := w.Conflicted(ctx); err == nil && len(files) > 0 {
			c.Files = files
		}
	}
	if !keep {
		return proto.PRStackUpdated{Conflict: c}, d.endUpdate(ctx, r, repo, u, true)
	}
	b, err := json.MarshalIndent(u, "", "\t")
	if err == nil {
		err = os.WriteFile(updateFile(r), b, 0o600)
	}
	if err != nil {
		return proto.PRStackUpdated{}, errors.Join(err, d.endUpdate(ctx, r, repo, u, true))
	}
	c.Path = u.Worktree
	return proto.PRStackUpdated{Conflict: c}, nil
}

// publish pushes what changed, all or none, then moves the branches here
// to it, with their worktrees' files.
func (d *Daemon) publish(ctx context.Context, r git.Repo, u *stackUpdate, by string) (proto.PRStackUpdated, error) {
	var res proto.PRStackUpdated
	// The branches as they were read, still: a commit made meanwhile isn't
	// in what goes out.
	for _, l := range u.Layers {
		if l.Local != "" && r.Tip(ctx, "refs/heads/"+l.Head) != l.Local {
			return res, fmt.Errorf("%s got commits while the stack was updated: update it again", l.Head)
		}
	}
	if err := d.canUpdate(ctx, u, by); err != nil {
		return res, err
	}
	var refs []git.PushedRef
	for _, l := range u.Layers {
		if l.To != l.GitHub {
			refs = append(refs, git.PushedRef{Branch: l.Head, From: l.GitHub, To: l.To})
			res.Pushed = append(res.Pushed, l.Head)
		}
	}
	if len(refs) > 0 {
		if err := r.PushTogether(ctx, u.Remote, refs); err != nil {
			return proto.PRStackUpdated{}, fmt.Errorf("pushing the stack: %w", err)
		}
	}
	var failed []string
	for _, l := range u.Layers {
		if l.Local == "" || l.To == l.Local {
			continue
		}
		if err := r.MoveBranch(ctx, l.Head, l.Local, l.To, l.Path); err != nil {
			failed = append(failed, fmt.Sprintf("%s: %v", l.Head, err))
			continue
		}
		res.Moved = append(res.Moved, l.Head)
		if l.Path != "" {
			d.git.poke(l.Path)
		}
	}
	if len(failed) > 0 {
		// Those pushed are safe on GitHub: the next update brings these level.
		return proto.PRStackUpdated{}, fmt.Errorf("GitHub has the stack updated, but not every branch here: %s", strings.Join(failed, "; "))
	}
	return res, nil
}

// endUpdate removes what an update made: gh stack's rebase, with abort,
// the worktree, the throwaway branches, and its record.
func (d *Daemon) endUpdate(ctx context.Context, r git.Repo, repo github.Repo, u *stackUpdate, abort bool) error {
	var errs []error
	if u.Worktree != "" {
		if abort {
			errs = append(errs, github.StackTool(ctx, u.Worktree, repo, "rebase", "--abort"))
		}
		// None left, where the update ended between layers.
		github.StackTool(ctx, u.Worktree, repo, "unstack", "--local")
	}
	d.clearUpdate(ctx, r)
	if err := os.Remove(updateFile(r)); err != nil && !errors.Is(err, os.ErrNotExist) {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// clearUpdate removes the worktree and the throwaway branches of an update,
// also one that kerod ended in the middle of.
func (d *Daemon) clearUpdate(ctx context.Context, r git.Repo) {
	cos, err := r.Checkouts(ctx)
	if err != nil {
		return
	}
	path := updatePath(r)
	for _, co := range cos {
		// By its folder too: in the middle of a rebase it is on no branch.
		if co.Branch == updateUp || path != "" && samePath(co.Path, path) {
			if _, err := r.RemoveCheckout(ctx, co.Path, true, ""); err != nil {
				d.log.Printf("removing a stack update's worktree %s: %v", co.Path, err)
			}
		}
	}
	for _, b := range []string{updateBase, updateLow, updateUp} {
		if r.HasBranch(b) {
			if _, err := r.DeleteBranch(ctx, b, true); err != nil {
				d.log.Printf("removing a stack update's branch %s: %v", b, err)
			}
		}
	}
}
