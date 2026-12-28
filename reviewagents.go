package main

import (
	"cmp"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"kero/internal/proto"

	"kero/locales"
)

// Review agents: the sessions started to review a repository's pull
// requests (proto.Session.Review), which the Review view shows under each
// one's row (pullrow.go), with the worktrees of those that closed and left
// theirs. A line shows its agent's status and goes to its session; the
// agent's terminal stays in the session, as the panel showing it would
// resize it.

// reviewAgent is a review of a pull request: its session, nil once it
// closed, leaving its worktree at path on branch, with files changed.
type reviewAgent struct {
	number  int
	session *proto.Session
	path    string
	branch  string
	files   int
}

// reviewTrees are the worktrees reviews left in a repository, and where to
// ask for them: a pane, or dir, a project's additional directory.
type reviewTrees struct {
	h               *host
	pane, dir, slug string
	list            []proto.ReviewWorktree
}

// worktreesKey names a repository's review worktrees, of a host: by dir
// too, as two clones of a repository have each their own.
func worktreesKey(h *host, dir, slug string) string { return draftsKey(h, slug) + "\x00" + dir }

// reviewAgents lists a repository's reviews on h, the pane's, or dir's when
// set: its review sessions, the newest first, then the review worktrees no
// session works in.
func (a *App) reviewAgents(h *host, dir, slug string) []reviewAgent {
	var out []reviewAgent
	for i := range a.st.Sessions {
		s := &a.st.Sessions[i]
		if s.Review == nil || a.hostOf(s.ID) != h || !strings.EqualFold(s.Review.Slug, slug) {
			continue
		}
		ra := reviewAgent{number: s.Review.Number, session: s}
		if s.Worktree != nil {
			ra.path, ra.branch = s.Worktree.Path, s.Worktree.Branch
		}
		out = append(out, ra)
	}
	slices.SortStableFunc(out, func(x, y reviewAgent) int { return cmp.Compare(y.session.Created, x.session.Created) })
	if ts := a.side.pulls.worktrees[worktreesKey(h, dir, slug)]; ts != nil {
		for _, wt := range ts.list {
			if !a.worktreeInUse(h, wt.Path) {
				out = append(out, reviewAgent{number: wt.Number, path: wt.Path, branch: wt.Branch, files: wt.Files})
			}
		}
	}
	return out
}

// prAgent returns the review of a pull request: its session while one
// is open, else a worktree a closed one left; false for none.
func (a *App) prAgent(h *host, dir, slug string, number int) (reviewAgent, bool) {
	var found reviewAgent
	ok := false
	for _, ra := range a.reviewAgents(h, dir, slug) {
		if ra.number != number {
			continue
		}
		if ra.session != nil {
			return ra, true
		}
		if !ok {
			found, ok = ra, true
		}
	}
	return found, ok
}

// worktreeInUse tells a worktree a session of h works in.
func (a *App) worktreeInUse(h *host, path string) bool {
	for i := range a.st.Sessions {
		s := &a.st.Sessions[i]
		if a.hostOf(s.ID) != h {
			continue
		}
		if s.Worktree != nil && sameHostPath(s.Worktree.Path, path) {
			return true
		}
		for _, p := range s.Panes {
			if proto.Within(p.WorkDir(), path) {
				return true
			}
		}
	}
	return false
}

// fetchReviewWorktrees asks a host for the worktrees reviews left in the
// repository of a pane, or of dir, which the Review view shows with its
// sessions. A kerod older than pr.worktrees, or than its Dir, has none to
// show.
func (a *App) fetchReviewWorktrees(h *host, pane, dir, slug string) {
	cl := h.cl
	if cl == nil || slug == "" {
		return
	}
	go func() {
		var wts []proto.ReviewWorktree
		err := cl.Call("pr.worktrees", proto.PRWorktreesParams{Pane: prPane(pane, dir), Dir: dir}, &wts)
		a.update(func() {
			if err != nil {
				return
			}
			ps := &a.side.pulls
			if ps.worktrees == nil {
				ps.worktrees = map[string]*reviewTrees{}
			}
			ps.worktrees[worktreesKey(h, dir, slug)] = &reviewTrees{h: h, pane: pane, dir: dir, slug: slug, list: wts}
		})
	}()
}

// refetchReviewWorktrees asks for the review worktrees the view shows
// anew, as a review session closed with its worktree or without.
func (a *App) refetchReviewWorktrees() {
	for _, ts := range a.side.pulls.worktrees {
		a.fetchReviewWorktrees(ts.h, ts.pane, ts.dir, ts.slug)
	}
}

// reviewAgentMenu is a review's menu: its session's, to go to and, of one
// started for the review, to close, which asks what goes with its
// worktree; a closed one's, to review again in its worktree, or remove it.
func (a *App) reviewAgentMenu(m *ui.Menu, s *proto.Session, pane *proto.Pane, it pullsItem, ra reviewAgent) {
	slug, pr := pullsSlug(it.l.res), *it.pr
	if ra.session != nil {
		id := ra.session.ID
		if m.Item(locales.PrsOpenAgent()).Chosen() {
			a.selectSession(id)
		}
	}
	if m.Item(locales.PrsOpenPage()).Chosen() {
		a.openPRPage(pane, it.dir, it.l.res.Remote, slug, pr)
	}
	if m.Item(locales.PrsOpen()).Chosen() {
		openURL(pr.URL)
	}
	if ra.session != nil && ra.session.Review == nil {
		return
	}
	m.Separator()
	if ra.session != nil {
		id := ra.session.ID
		if l := ra.session.Launch; l != nil && l.Phase == proto.SetupFailed && m.Item(locales.CommonTryAgain()).Chosen() {
			a.restartSession(ra.session.Lead)
		}
		if m.Item(locales.ActionCloseSession()).Chosen() {
			a.defer_(func() { a.closeSession(id, true) })
		}
		return
	}
	if m.Item(locales.PrsReviewAgain()).Disabled(!it.listed).Chosen() {
		a.askReview(s, pane, it.dir, it.l.res.Remote, slug, pr, reviewWorktree)
	}
	if m.Item(locales.PrsRemoveWorktreeItem()).Chosen() {
		a.askRemoveReviewWorktree(pane.ID, it.dir, ra)
	}
}

// askRemoveReviewWorktree removes a closed review's worktree, of the pane's
// repository or of dir's, once the user says so, warned of the changed
// files it would lose.
func (a *App) askRemoveReviewWorktree(pane, dir string, ra reviewAgent) {
	h := a.hostOf(pane)
	path := h.shortDir(ra.path)
	remove := func(force bool) func() {
		return func() {
			p := proto.PRWorktreeRemoveParams{Pane: prPane(pane, dir), Dir: dir, Path: ra.path, Force: force}
			a.callOn(h, "pr.worktree.remove", p, func(err error) {
				if err != nil {
					a.toast(locales.WorktreeRemoveFailed(err.Error()))
				}
				a.refetchReviewWorktrees()
			})
		}
	}
	cf := &confirmation{open: true, title: locales.PrsRemoveWorktreeTitle(ra.number), detail: locales.PrsRemoveWorktreeDetail(path, ra.branch),
		action: locales.WorktreeRemove(), destroy: true, run: remove(false)}
	if ra.files > 0 {
		cf.detail = locales.PrsRemoveWorktreeDirty(ra.files, path) + " " + cf.detail
		cf.action, cf.run = locales.WorktreeRemoveAnyway(), remove(true)
	}
	a.confirm = cf
}

// agentButton goes to the session of a pull request's review agent, its
// status beside its label.
func (a *App) agentButton(c *ui.Context, pal *palette, s *proto.Session) {
	b := ui.ButtonBase(c.Key("agent")).Height(24).Padding(0, 8, 0, 6).Gap(5).Radius(6).AlignItems(ui.Center).Shrink(0).
		TextColor(pal.textMuted).Label(locales.PrsOpenAgent()).Tooltip(locales.PrsOpenAgent())
	if b.Hovered() || b.Pressed() {
		b.Background(pal.rowHover).TextColor(pal.text)
	}
	b.Children(func() {
		statusIconP(c, pal, s.Status, s.Unread, s.Progress, 12)
		ui.Text(c, locales.PrsAgent()).FontSize(12).FontWeight(500).SingleLine()
	})
	if b.Clicked() {
		a.selectSession(s.ID)
	}
}

// reviewBadge marks a review session's row in the sidebar.
func reviewBadge(c *ui.Context, pal *palette, s *proto.Session) {
	if s.Review == nil {
		return
	}
	ui.Box(c.Key("review-badge")).Height(16).Padding(0, 5).Radius(4).Center().Shrink(0).Background(pal.accent.Alpha(0.14)).
		Tooltip(locales.SessionReviewTip(s.Review.Number, s.Review.Slug)).Children(func() {
		ui.Text(c, locales.SessionReview()).FontSize(10.5).FontWeight(600).TextColor(pal.accent).SingleLine()
	})
}
