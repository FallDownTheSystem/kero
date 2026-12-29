package daemon

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"kero/internal/git"
	"kero/internal/github"
	"kero/internal/proto"
)

// Stacks of pull requests, for the Review view and kero pr stack: GitHub's,
// the pull requests that go into one another without being linked there,
// and the local branches that build on them, or on one another, and have
// no pull request yet. stackupdate.go brings one up to date.

// localStack is what the repository's own branches tell of its stacks.
type localStack struct {
	branches map[string]git.Branch
	own      map[string]map[string]bool // each branch's commits beyond trunk, by its name
	below    map[string]string          // the branch each one builds on, "" for trunk
}

// stackBranch tells a local branch that can be a layer: not one of a
// review, or of an update under way, nor one whose remote's is gone, as
// after a merge.
func stackBranch(b git.Branch, def string) bool {
	return !b.Remote && !b.Tag && !b.Gone && b.Name != def && !reviewBranchRe.MatchString(b.Name) && !strings.HasPrefix(b.Name, updatePrefix)
}

// localStacks reads the local branches and what each builds on, beyond
// trunk.
func localStacks(ctx context.Context, r git.Repo, trunk, def string) (localStack, error) {
	ls := localStack{branches: map[string]git.Branch{}, own: map[string]map[string]bool{}, below: map[string]string{}}
	list, err := r.Branches(ctx)
	if err != nil {
		return ls, err
	}
	commits, err := r.Unmerged(ctx, trunk)
	if err != nil {
		return ls, err
	}
	var names []string // the newest first, as list is
	for _, b := range list {
		if !b.Remote && !b.Tag {
			ls.branches[b.Name] = b
		}
		if !stackBranch(b, def) || commits[b.Head] == nil {
			continue
		}
		own := map[string]bool{}
		for next := []string{b.Head}; len(next) > 0; next = next[1:] {
			if ps, ok := commits[next[0]]; ok && !own[next[0]] {
				own[next[0]] = true
				next = append(next, ps...)
			}
		}
		ls.own[b.Name] = own
		names = append(names, b.Name)
	}
	for _, name := range names {
		for _, on := range names {
			// The nearest below: of those whose tip it has, the one with most.
			if tip := ls.branches[on].Head; on != name && tip != ls.branches[name].Head && ls.own[name][tip] && len(ls.own[on]) > len(ls.own[ls.below[name]]) {
				ls.below[name] = on
			}
		}
	}
	// One made to stack on another does before it has a commit of its own,
	// and still does once that was rewritten: its commits don't tell.
	for _, name := range names {
		on := r.StackOn(ctx, name)
		if on == "" || on == name || ls.own[on] == nil {
			continue
		}
		tip := ls.branches[name].Head
		if tip == ls.branches[on].Head || ls.below[name] == "" && !ls.own[on][tip] {
			ls.below[name] = on
		}
	}
	return ls, nil
}

// stacksFor returns the stacks of remote's repository, as GitHub and the
// local branches have them. What of the local branches can't be read
// leaves GitHub's as they are.
func (d *Daemon) stacksFor(ctx context.Context, r git.Repo, remote string, repo github.Repo) ([]proto.PRStack, error) {
	open, stacks, err := github.Stacks(ctx, r.Root, repo)
	if err != nil || !repo.HasStacks() {
		return nil, err
	}
	def := r.RemoteDefault(remote)
	ls, err := localStacks(ctx, r, "refs/remotes/"+remote+"/"+def, def)
	if err != nil {
		d.log.Printf("the stacks of %s's branches: %v", r.Root, err)
	}
	return joinStacks(ctx, r, remote, def, open, stacks, ls), nil
}

// joinStacks puts what is stacked together: each of GitHub's stacks, and
// what else goes on top of it; then chains of pull requests and branches
// that are in none.
func joinStacks(ctx context.Context, r git.Repo, remote, def string, open []github.Layer, stacks []github.Stack, ls localStack) []proto.PRStack {
	pr := map[string]github.Layer{} // the open pull requests by their branches
	for _, l := range open {
		pr[l.Head] = l
	}
	placed := map[string]bool{}
	var out []proto.PRStack
	for _, s := range stacks {
		ps := protoStack(ctx, r, remote, s, ls)
		for _, l := range s.Layers {
			placed[l.Head] = true
		}
		out = append(out, ps)
	}
	// What goes on top of a branch: a pull request into it, else a branch
	// with none that builds on it.
	above := func(name string) string {
		for _, l := range open {
			if l.Base == name && !placed[l.Head] {
				return l.Head
			}
		}
		best := ""
		for b, on := range ls.below {
			if _, has := pr[b]; on == name && !has && !placed[b] && (best == "" || ls.branches[b].Time > ls.branches[best].Time || ls.branches[b].Time == ls.branches[best].Time && b < best) {
				best = b
			}
		}
		return best
	}
	// Branches alone make a stack where someone works on them: a repository
	// keeps old ones for years.
	checkedOut := func(layers []proto.PRLayer) bool {
		return slices.ContainsFunc(layers, func(l proto.PRLayer) bool { return l.Number == 0 && l.Worktree != "" })
	}
	// used: someone works on what they go on top of.
	climb := func(from string, used bool) []proto.PRLayer {
		var layers []proto.PRLayer
		for name := above(from); name != ""; name = above(name) {
			placed[name] = true
			if l, ok := pr[name]; ok {
				pl := prLayer(ctx, r, remote, l, ls)
				pl.Loose = true
				layers = append(layers, pl)
				continue
			}
			b := ls.branches[name]
			n := len(ls.own[name])
			for c := range ls.own[ls.below[name]] {
				if ls.own[name][c] {
					n--
				}
			}
			layers = append(layers, proto.PRLayer{Head: name, HeadOID: b.Head, Title: b.Subject, Commits: n, Unpushed: b.Upstream == "" || strings.TrimPrefix(b.Upstream, remote+"/") != name,
				Worktree: b.Worktree, Behind: ls.below[name] != "" && !ls.own[name][ls.branches[ls.below[name]].Head]})
		}
		// Those on top that no one works on, and that have no pull request.
		for len(layers) > 0 && layers[len(layers)-1].Number == 0 && !used && !checkedOut(layers) {
			layers = layers[:len(layers)-1]
		}
		return layers
	}
	for i := range out {
		if ls := out[i].Layers; len(ls) > 0 {
			out[i].Layers = append(ls, climb(ls[len(ls)-1].Head, false)...)
		}
	}
	var roots []string
	for _, l := range open {
		if _, stacked := pr[l.Base]; !stacked {
			roots = append(roots, l.Head)
		}
	}
	var alone []string
	for b := range ls.own {
		if _, has := pr[b]; !has && ls.below[b] == "" {
			alone = append(alone, b)
		}
	}
	slices.SortFunc(alone, func(a, b string) int {
		return cmp.Or(cmp.Compare(ls.branches[b].Time, ls.branches[a].Time), cmp.Compare(a, b))
	})
	for _, root := range append(roots, alone...) {
		if placed[root] {
			continue
		}
		placed[root] = true
		s := proto.PRStack{Base: def}
		var first proto.PRLayer
		if l, ok := pr[root]; ok {
			first = prLayer(ctx, r, remote, l, ls)
			first.Loose, s.Base = true, l.Base
		} else {
			b := ls.branches[root]
			first = proto.PRLayer{Head: root, HeadOID: b.Head, Title: b.Subject, Commits: len(ls.own[root]), Unpushed: b.Upstream == "" || strings.TrimPrefix(b.Upstream, remote+"/") != root, Worktree: b.Worktree}
		}
		rest := climb(root, first.Number == 0 && first.Worktree != "")
		s.Layers = append([]proto.PRLayer{first}, rest...)
		if len(s.Layers) > 1 {
			out = append(out, s)
		}
	}
	return out
}

func protoStack(ctx context.Context, r git.Repo, remote string, s github.Stack, ls localStack) proto.PRStack {
	ps := proto.PRStack{Number: s.Number, Base: s.Base}
	for _, l := range s.Layers {
		ps.Layers = append(ps.Layers, prLayer(ctx, r, remote, l, ls))
	}
	return ps
}

// prLayer is a pull request of a stack, with what its local branch tells.
func prLayer(ctx context.Context, r git.Repo, remote string, l github.Layer, ls localStack) proto.PRLayer {
	pl := layerOf(l)
	b, ok := ls.branches[l.Head]
	if !ok || b.Upstream != "" && b.Upstream != remote+"/"+l.Head {
		return pl
	}
	pl.Worktree = b.Worktree
	if l.State == "OPEN" && b.Head != l.HeadOID {
		// What the branch had once, and was rewritten here since, it lacks on
		// purpose.
		pl.Stale = r.Tip(ctx, l.HeadOID) == "" || !r.IsAncestor(ctx, l.HeadOID, b.Head) && !r.Had(ctx, l.Head, l.HeadOID)
	}
	return pl
}

// layerOf is a pull request of a stack as GitHub alone tells it.
func layerOf(l github.Layer) proto.PRLayer {
	return proto.PRLayer{Number: l.Number, Title: l.Title, URL: l.URL, State: l.State, Draft: l.Draft, Head: l.Head, HeadOID: l.HeadOID,
		MergeState: l.MergeState, Checks: l.Checks, Review: l.Review, Behind: l.Behind}
}

// stackTarget is the stack a pr.stack call names, and its repository.
func (d *Daemon) stackTarget(ctx context.Context, p proto.PRStackParams) (reviewTarget, *github.Stack, error) {
	t, err := d.reviewTargetIn(ctx, p.Dir, p.Pane, "", p.Remote, p.Number)
	if err != nil {
		return t, nil, err
	}
	if t.number == 0 {
		st, err := t.r.Status(ctx)
		if err != nil {
			return t, nil, err
		}
		if st.Branch == "" {
			return t, nil, errors.New("HEAD is on no branch: name a pull request of the stack")
		}
		_, name, err := t.r.PushRemote(ctx, st.Branch)
		if err != nil {
			return t, nil, err
		}
		pr, err := github.ForBranch(ctx, t.r.Root, t.repo, t.repo.Owner, name)
		if err != nil {
			return t, nil, err
		}
		if pr == nil {
			return t, nil, fmt.Errorf("%s has no open pull request: name one of the stack", st.Branch)
		}
		t.number = pr.Number
	}
	s, err := github.StackOf(ctx, t.r.Root, t.repo, t.number)
	if err != nil {
		return t, nil, err
	}
	if s == nil {
		return t, nil, fmt.Errorf("#%d is in no stack", t.number)
	}
	return t, s, nil
}

// prStack returns a stack, as pr.stack asks for it.
func (d *Daemon) prStack(p proto.PRStackParams) (proto.PRStack, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	t, s, err := d.stackTarget(ctx, p)
	if err != nil {
		return proto.PRStack{}, err
	}
	return protoStack(ctx, t.r, t.remote, *s, d.branchesOnly(ctx, t.r)), nil
}

// branchesOnly is what prLayer takes of the local branches, without what
// they build on.
func (d *Daemon) branchesOnly(ctx context.Context, r git.Repo) localStack {
	ls := localStack{branches: map[string]git.Branch{}}
	list, err := r.Branches(ctx)
	if err != nil {
		d.log.Printf("the branches of %s: %v", r.Root, err)
	}
	for _, b := range list {
		if !b.Remote && !b.Tag {
			ls.branches[b.Name] = b
		}
	}
	return ls
}

// prStackLink makes a stack of open pull requests, as pr.stack.link asks.
func (d *Daemon) prStackLink(p proto.PRStackLinkParams) error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	t, err := d.reviewTargetIn(ctx, p.Dir, p.Pane, "", p.Remote, 0)
	if err != nil {
		return err
	}
	return github.LinkStack(ctx, t.r.Root, t.repo, p.Numbers)
}

// stackRef is a branch of a stack to open pull requests of: the ref it is
// read by, here first, else as last fetched.
func stackRef(r git.Repo, remote, branch string) string {
	if r.HasBranch(branch) {
		return "refs/heads/" + branch
	}
	return "refs/remotes/" + remote + "/" + branch
}

// prStackDraft says what a pull request of each branch would bring.
func (d *Daemon) prStackDraft(p proto.PRStackDraftParams) ([]proto.PRStackDraft, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	t, err := d.reviewTargetIn(ctx, p.Dir, p.Pane, "", p.Remote, 0)
	if err != nil {
		return nil, err
	}
	out := []proto.PRStackDraft{}
	base, on := p.Base, "refs/remotes/"+t.remote+"/"+p.Base
	if t.r.Tip(ctx, on) == "" {
		on = "refs/heads/" + p.Base
	}
	for _, b := range p.Branches {
		if !t.r.HasBranch(b) {
			return nil, fmt.Errorf("no branch %s here", b)
		}
		dr := proto.PRStackDraft{Branch: b, Base: base}
		tip := t.r.Tip(ctx, "refs/heads/"+b)
		mb, err := t.r.MergeBase(ctx, on, tip)
		if err != nil {
			return nil, fmt.Errorf("%s has no history in common with %s", b, base)
		}
		commits, err := t.r.Log(ctx, git.LogOptions{Revs: []string{mb + ".." + tip}, Max: 250})
		if err != nil {
			return nil, err
		}
		files, err := t.r.Changes(ctx, mb, tip)
		if err != nil {
			return nil, err
		}
		dr.Commits, dr.Files = len(commits), len(files)
		if len(commits) > 0 {
			// The first commit's, as it most often says what the branch is for.
			if info, err := t.r.Show(ctx, commits[len(commits)-1].Hash); err == nil {
				title, body, _ := strings.Cut(strings.TrimSpace(info.Message), "\n")
				dr.Title = title
				if len(commits) == 1 {
					dr.Body = strings.TrimSpace(body)
				}
			}
		}
		out = append(out, dr)
		base, on = b, "refs/heads/"+b
	}
	return out, nil
}

// prStackOpen pushes branches, opens a pull request of each and links
// them, as pr.stack.open asks: the lowest first, so that each has the one
// it goes into. It stops at the first that fails, leaving those opened,
// linked as far as they go.
func (d *Daemon) prStackOpen(p proto.PRStackOpenParams) (proto.PRStackOpened, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	res := proto.PRStackOpened{Numbers: []int{}, URLs: []string{}}
	t, err := d.reviewTargetIn(ctx, p.Dir, p.Pane, "", p.Remote, 0)
	if err != nil {
		return res, err
	}
	if len(p.PRs) == 0 {
		return res, errors.New("no branch to open a pull request of")
	}
	unlock, err := lockRepo(ctx, t.r.Common)
	if err != nil {
		return res, err
	}
	defer unlock()
	var refs []git.PushedRef
	for _, dr := range p.PRs {
		if strings.TrimSpace(dr.Title) == "" {
			return res, fmt.Errorf("the pull request of %s needs a title", dr.Branch)
		}
		if remote, name, err := t.r.PushRemote(ctx, dr.Branch); err != nil {
			return res, err
		} else if remote != t.remote || name != dr.Branch {
			return res, fmt.Errorf("%s pushes to %s/%s: a stack's branches are all %s's, by their own names", dr.Branch, remote, name, t.remote)
		}
		tip := t.r.Tip(ctx, "refs/heads/"+dr.Branch)
		if tip == "" {
			return res, fmt.Errorf("no branch %s here", dr.Branch)
		}
		refs = append(refs, git.PushedRef{Branch: dr.Branch, To: tip})
	}
	// Over nothing: a branch the remote has with other commits is refused.
	if err := t.r.PushNew(ctx, t.remote, refs); err != nil {
		return res, fmt.Errorf("pushing the branches: %w", err)
	}
	numbers, base := slices.Clone(p.Below), p.Base
	for _, dr := range p.PRs {
		url, err := github.Create(ctx, t.r.Root, t.repo, github.New{Base: base, Head: dr.Branch, HeadOwner: t.repo.Owner,
			Title: strings.TrimSpace(dr.Title), Body: strings.TrimSpace(dr.Body), Draft: p.Draft})
		if err != nil {
			res.Error = fmt.Sprintf("%s: %v", dr.Branch, err)
			break
		}
		_, n, ok := github.ParsePRURL(url)
		if !ok {
			res.Error = fmt.Sprintf("gh made a pull request of %s at %q", dr.Branch, url)
			break
		}
		res.Numbers, res.URLs = append(res.Numbers, n), append(res.URLs, url)
		numbers, base = append(numbers, n), dr.Branch
	}
	if len(res.Numbers) > 0 && len(numbers) > 1 {
		if err := github.LinkStack(ctx, t.r.Root, t.repo, numbers); err != nil && res.Error == "" {
			res.Error = "the pull requests are open, but not linked: " + err.Error()
		}
	}
	d.prw.poke()
	return res, nil
}

// stacksOn returns the open pull request t's branch would be stacked on:
// the one whose branch is t's base, 0 for none. With find, it first makes
// that the base, when the branch builds on such a one's.
func (d *Daemon) stacksOn(ctx context.Context, t *prTarget, find bool) int {
	def := t.r.RemoteDefault(t.remote)
	if !t.repo.HasStacks() || !strings.EqualFold(t.headOwner, t.repo.Owner) {
		return 0
	}
	on := t.base
	if find {
		on = t.r.StackOn(ctx, t.st.Branch)
		if ls, err := localStacks(ctx, t.r, "refs/remotes/"+t.remote+"/"+def, def); err == nil && ls.below[t.st.Branch] != "" {
			on = ls.below[t.st.Branch]
		}
	}
	if on == "" || on == def {
		return 0
	}
	pr, err := github.ForBranch(ctx, t.r.Root, t.repo, t.repo.Owner, on)
	if err != nil || pr == nil {
		return 0
	}
	if find {
		// As the pull request has it, which the draft compares with.
		if t.r.Tip(ctx, "refs/remotes/"+t.remote+"/"+on) == "" {
			if err := t.r.FetchRef(ctx, t.remote, "refs/heads/"+on, "refs/remotes/"+t.remote+"/"+on); err != nil {
				return 0
			}
		}
		t.base = on
	}
	return pr.Number
}

// linkCreated puts a pull request just made in a stack with the one whose
// branch it goes into, and those that one goes into, if any.
func (d *Daemon) linkCreated(ctx context.Context, t prTarget, url string) error {
	below := d.stacksOn(ctx, &t, false)
	_, number, ok := github.ParsePRURL(url)
	if below == 0 || !ok {
		return nil
	}
	numbers := []int{number}
	for base := t.base; below != 0 && !slices.Contains(numbers, below); {
		numbers = append([]int{below}, numbers...)
		if s, err := github.StackOf(ctx, t.r.Root, t.repo, below); err != nil {
			return err
		} else if s != nil {
			break // it has those below
		}
		pr, err := github.ForBranch(ctx, t.r.Root, t.repo, t.repo.Owner, base)
		if err != nil || pr == nil {
			break
		}
		base, t.base = pr.Base, pr.Base
		below = d.stacksOn(ctx, &t, false)
	}
	return github.LinkStack(ctx, t.r.Root, t.repo, numbers)
}

// movedOnly clears Outdated of the reviews of a stack's pull requests that
// only moved onto a newer one below, their own changes the same: GitHub
// keeps an approval over that too.
func (d *Daemon) movedOnly(ctx context.Context, r git.Repo, remote string, stacks []proto.PRStack, prs []github.PR) {
	for _, s := range stacks {
		if s.Number == 0 {
			continue
		}
		below, merged := "", []string{}
		for _, l := range s.Layers {
			switch {
			case l.State == "MERGED":
				merged = append(merged, l.HeadOID)
			case l.State == "OPEN" && l.Number != 0:
				if i := slices.IndexFunc(prs, func(p github.PR) bool { return p.Number == l.Number }); i >= 0 {
					for j, rv := range prs[i].Reviewers {
						if rv.Outdated && d.sameChange(ctx, r, remote, s.Base, rv.Commit, l.HeadOID, below, merged) {
							prs[i].Reviewers[j].Outdated = false
						}
					}
				}
				below = l.HeadOID
			}
		}
	}
}

// sameChange tells that the pull request at head, on below, "" for base,
// changes what it did at was, the commit reviewed: the same commits by
// what each changes, on top of ones that are below it still, or merged.
func (d *Daemon) sameChange(ctx context.Context, r git.Repo, remote, base, was, head, below string, merged []string) bool {
	key := r.Common + "\x00" + was + "\x00" + head + "\x00" + below
	if same, ok := d.sameChanges.Load(key); ok {
		return same.(bool)
	}
	need := slices.DeleteFunc([]string{was, head, below}, func(c string) bool { return c == "" || r.Tip(ctx, c) != "" })
	trunk := "refs/remotes/" + remote + "/" + base
	fctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := r.FetchCommits(fctx, remote, need, "refs/heads/"+base, trunk); err != nil {
		return false // not known, and asked again
	}
	same := func() bool {
		now, err := r.Only(ctx, head, below, trunk)
		if err != nil || len(now) == 0 {
			return false
		}
		then, err := r.Only(ctx, was, trunk)
		if err != nil || len(then) < len(now) {
			return false
		}
		under := []string{}
		if below != "" {
			if under, err = r.Only(ctx, below, trunk); err != nil {
				return false
			}
		}
		ids, err := r.PatchIDs(ctx, slices.Concat(now, then, under))
		if err != nil {
			return false
		}
		for i, c := range now {
			if ids[c] == "" || ids[c] != ids[then[i]] {
				return false
			}
		}
		if len(then) == len(now) {
			return true
		}
		// The next one down was the one below's, or else a commit this pull
		// request had and dropped.
		next := then[len(now)]
		return slices.ContainsFunc(under, func(c string) bool { return ids[c] != "" && ids[c] == ids[next] }) ||
			slices.ContainsFunc(merged, func(m string) bool { return r.IsAncestor(ctx, next, m) })
	}()
	d.sameChanges.Store(key, same)
	return same
}
