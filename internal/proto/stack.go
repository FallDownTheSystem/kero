package proto

// Stacks of pull requests, each of which goes into the branch of the one
// below: GitHub's own, and those of local branches with none yet.

type (
	// PRStack is a stack of a repository's: Number is GitHub's of it, 0 for
	// one it has none of, as branches alone, or pull requests that go into
	// one another and aren't linked. Base is the branch it lands on, and
	// Layers its pull requests or branches, the lowest first, merged ones
	// too.
	PRStack struct {
		Number int       `json:"number,omitempty"`
		Base   string    `json:"base"`
		Layers []PRLayer `json:"layers"`
	}
	// PRLayer is a pull request of a stack, or, with Number 0, a branch
	// that has none yet. State is OPEN, CLOSED or MERGED; MergeState,
	// Checks and Review as PRActions' and PullRequest's. Behind: it lacks
	// the newest commit of the layer below. Stale: the local branch of its
	// name lacks commits GitHub has, as after GitHub rebased it. Commits
	// counts a branch's own, and Unpushed says it was never pushed.
	// Worktree is where its branch is checked out, "" for nowhere. Loose: a
	// pull request that goes into the layer below, but that GitHub hasn't in
	// the stack.
	PRLayer struct {
		Number     int    `json:"number,omitempty"`
		Title      string `json:"title,omitempty"`
		URL        string `json:"url,omitempty"`
		State      string `json:"state,omitempty"`
		Draft      bool   `json:"draft,omitempty"`
		Head       string `json:"head"`
		HeadOID    string `json:"headOid,omitempty"`
		MergeState string `json:"mergeState,omitempty"`
		Checks     string `json:"checks,omitempty"`
		Review     string `json:"review,omitempty"`
		Behind     bool   `json:"behind,omitempty"`
		Stale      bool   `json:"stale,omitempty"`
		Commits    int    `json:"commits,omitempty"`
		Unpushed   bool   `json:"unpushed,omitempty"`
		Worktree   string `json:"worktree,omitempty"`
		Loose      bool   `json:"loose,omitempty"`
	}

	// PRStackParams ask for the stack pull request Number is in (pr.stack),
	// of Remote's repository of Dir's, else of Pane's; with no Number, the
	// one of the pane's branch.
	PRStackParams struct {
		Pane   string `json:"pane"`
		Dir    string `json:"dir,omitempty"`
		Remote string `json:"remote,omitempty"`
		Number int    `json:"number,omitempty"`
	}
	// PRStackUpdateParams bring a stack up to date (pr.stack.update), by
	// Op: "" to start, which brings its local branches level with GitHub,
	// puts each back on the one below, the lowest on the stack's base too
	// with Trunk, and pushes them together. A conflict undoes all of it,
	// unless Keep, which leaves it in a worktree of its own to resolve,
	// then "continue", or "abort". "install" installs gh's stack extension,
	// which it takes. By is the pane it is asked from, whose agent isn't
	// waited for.
	PRStackUpdateParams struct {
		PRStackParams
		Op    string `json:"op,omitempty"`
		Trunk bool   `json:"trunk,omitempty"`
		Keep  bool   `json:"keep,omitempty"`
		By    string `json:"by,omitempty"`
	}
	// PRStackUpdated is what an update did: the branches it Pushed, and the
	// local ones it Moved; or the Conflict it met. NoTool: gh has no stack
	// extension on the host, and nothing was done.
	PRStackUpdated struct {
		Pushed   []string         `json:"pushed,omitempty"`
		Moved    []string         `json:"moved,omitempty"`
		Conflict *PRStackConflict `json:"conflict,omitempty"`
		NoTool   bool             `json:"noTool,omitempty"`
	}
	// PRStackConflict is where an update met a conflict: of Head's commits,
	// pull request Number's, on Onto, in Files; Path the worktree it was
	// left in, "" when it was undone.
	PRStackConflict struct {
		Number int      `json:"number,omitempty"`
		Head   string   `json:"head"`
		Onto   string   `json:"onto"`
		Files  []string `json:"files"`
		Path   string   `json:"path,omitempty"`
	}

	// PRStackLinkParams make a stack on GitHub of open pull requests that
	// go into one another, Numbers, the lowest first (pr.stack.link).
	PRStackLinkParams struct {
		Pane    string `json:"pane"`
		Dir     string `json:"dir,omitempty"`
		Remote  string `json:"remote,omitempty"`
		Numbers []int  `json:"numbers"`
	}

	// PRStackDraftParams ask what pull requests of Branches, the lowest
	// first, would bring (pr.stack.draft), the first into Base.
	PRStackDraftParams struct {
		Pane     string   `json:"pane"`
		Dir      string   `json:"dir,omitempty"`
		Remote   string   `json:"remote,omitempty"`
		Base     string   `json:"base"`
		Branches []string `json:"branches"`
	}
	// PRStackDraft is a pull request to make of a branch of a stack: how
	// many commits and files it has beyond the one below, and a title and a
	// description to start from.
	PRStackDraft struct {
		Branch  string `json:"branch"`
		Base    string `json:"base"`
		Commits int    `json:"commits"`
		Files   int    `json:"files"`
		Title   string `json:"title"`
		Body    string `json:"body,omitempty"`
	}
	// PRStackOpenParams push the branches of PRs, the lowest first, open a
	// pull request of each into the one before, the first into Base, and
	// make a stack of them (pr.stack.open), with Below, the open pull
	// requests under them already, the lowest first.
	PRStackOpenParams struct {
		Pane   string         `json:"pane"`
		Dir    string         `json:"dir,omitempty"`
		Remote string         `json:"remote,omitempty"`
		Base   string         `json:"base"`
		Below  []int          `json:"below,omitempty"`
		PRs    []PRStackDraft `json:"prs"`
		Draft  bool           `json:"draft,omitempty"`
	}
	// PRStackOpened are the numbers and URLs of the pull requests opened,
	// in PRs' order; Error, why the next wasn't, or they weren't linked,
	// which leaves those opened.
	PRStackOpened struct {
		Numbers []int    `json:"numbers"`
		URLs    []string `json:"urls"`
		Error   string   `json:"error,omitempty"`
	}
)

// Open returns the stack's open layers, the lowest first.
func (s *PRStack) Open() []PRLayer {
	var out []PRLayer
	for _, l := range s.Layers {
		if l.State == "OPEN" {
			out = append(out, l)
		}
	}
	return out
}

// UpTo returns the open layers a merge of pull request number takes, it
// and each below, the lowest first; none when it isn't an open one.
func (s *PRStack) UpTo(number int) []PRLayer {
	open := s.Open()
	for i, l := range open {
		if l.Number == number {
			return open[:i+1]
		}
	}
	return nil
}

// Ready tells a layer that GitHub merges as it is, once those below are.
func (l PRLayer) Ready() bool {
	if l.State != "OPEN" || l.Draft || l.Behind {
		return false
	}
	switch l.MergeState {
	case "CLEAN", "HAS_HOOKS", "UNSTABLE":
		return true
	}
	return false
}

// Mergeable returns the open layers that are ready from the bottom up, up
// to the first that isn't.
func (s *PRStack) Mergeable() []PRLayer {
	open := s.Open()
	for i, l := range open {
		if !l.Ready() {
			return open[:i]
		}
	}
	return open
}

// Outdated returns the open layers an update would move: those that lack
// what the one below has, with each above, and those whose local branch
// lacks what GitHub has.
func (s *PRStack) Outdated() []PRLayer {
	var out []PRLayer
	behind := false
	for _, l := range s.Open() {
		behind = behind || l.Behind
		if behind || l.Stale {
			out = append(out, l)
		}
	}
	return out
}
