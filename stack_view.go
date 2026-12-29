package main

import (
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"kero/internal/github"
	"kero/internal/proto"

	"kero/locales"
)

// Stacks in the Review view: the pull requests of one as a group, on a
// line that ends at the branch they land on, whose header has the next
// thing the stack needs; and a stack on the page of one of its pull
// requests. stack_form.go opens the pull requests of a stack's branches.

// stackPart is what of a stack a line of the list shows; stackRow is a
// pull request's row, or no part of one.
type stackPart int

const (
	stackRow    stackPart = iota
	stackHead             // its header
	stackThin             // a pull request the list hasn't, as one merged or filtered out
	stackBranch           // a branch with no pull request yet
	stackMerged           // several merged, as one line
	stackBase             // the branch it lands on
)

// stackGroup is a stack of the list, and what its actions are done by.
type stackGroup struct {
	st  *proto.PRStack
	key string // of pullsState.stacks
	own bool   // the user's, as far as is known: Update pushes its branches
}

// stackState is what the user did with a stack, and what came of its last
// update, of the commits of its branches as at has them.
type stackState struct {
	folded   bool
	busy     bool
	at       string
	failed   string
	conflict *proto.PRStackConflict
}

// stackAt is where a stack is: the pane it is seen from, and its
// repository's remote, or dir's, a project's additional directory.
type stackAt struct {
	session, pane, root, dir, remote, slug string
}

func (it pullsItem) stackAt(s *proto.Session, pane *proto.Pane) stackAt {
	return stackAt{s.ID, pane.ID, pane.Git.Root, it.dir, it.l.res.Remote, pullsSlug(it.l.res)}
}

// key names a line of a stack that is no pull request's row.
func (it pullsItem) key() string {
	k := "stack\x00" + it.dir + "\x00" + it.stack.key + "\x00" + strconv.Itoa(int(it.part))
	if it.layer != nil {
		k += "\x00" + it.layer.Head
	}
	return k
}

// stackTips are the commits of a stack's branches, in one string.
func stackTips(st *proto.PRStack) string {
	var b strings.Builder
	for _, l := range st.Layers {
		b.WriteString(l.HeadOID + " " + l.State + " ")
	}
	return b.String()
}

// stateOf is what is kept of the stack key names, made the first time.
func (ps *pullsState) stateOf(key string) *stackState {
	if ps.stacks == nil {
		ps.stacks = map[string]*stackState{}
	}
	ss := ps.stacks[key]
	if ss == nil {
		ss = &stackState{}
		ps.stacks[key] = ss
	}
	return ss
}

// branchStack tells a stack of branches alone, which shows but in To
// Review.
func (a *App) branchStack(st proto.PRStack) bool {
	return a.side.pulls.filter != github.FilterReview && !slices.ContainsFunc(st.Layers, func(l proto.PRLayer) bool { return l.Number != 0 })
}

// stackItems are the lines of stack i of l's: its header, then, unless
// folded, its layers, the newest first, and its base. The reviews of its
// pull requests are taken from reviews.
func (a *App) stackItems(h *host, dir string, l *pullsList, i int, reviews map[int]prRowReview) []pullsItem {
	st := &l.res.Stacks[i]
	g := &stackGroup{st: st, key: draftsKey(h, pullsSlug(l.res)) + "\x00" + st.Layers[0].Head}
	listed := map[int]*proto.PullRequest{}
	for i := range l.res.PRs {
		pr := &l.res.PRs[i]
		listed[pr.Number] = pr
	}
	merged := 0
	for _, la := range st.Layers {
		if la.State == "MERGED" {
			merged++
		}
		pr := listed[la.Number]
		g.own = g.own || la.Worktree != "" || la.Number == 0 || pr != nil && l.res.Viewer != "" && strings.EqualFold(pr.Author, l.res.Viewer)
	}
	var rows []pullsItem
	add := func(it pullsItem) {
		it.dir, it.l, it.stack, it.top = dir, l, g, len(rows) == 0
		rows = append(rows, it)
	}
	for i := len(st.Layers) - 1; i >= 0; i-- {
		la := &st.Layers[i]
		rv, reviewed := reviews[la.Number]
		if la.Number == 0 {
			add(pullsItem{part: stackBranch, layer: la})
			continue
		}
		delete(reviews, la.Number)
		switch pr := listed[la.Number]; {
		case pr != nil:
			add(pullsItem{pr: pr, listed: true, review: rv, layer: la})
		case reviewed && rv.mark != draftNone:
			pr := layerPR(st, *la)
			add(pullsItem{pr: &pr, review: rv, layer: la})
		case la.State == "MERGED" && merged > 2:
			// In one line, in place of the last of them.
			if !slices.ContainsFunc(rows, func(it pullsItem) bool { return it.part == stackMerged }) {
				add(pullsItem{part: stackMerged, others: merged})
			}
		default:
			add(pullsItem{part: stackThin, layer: la})
		}
	}
	add(pullsItem{part: stackBase})
	head := pullsItem{dir: dir, l: l, stack: g, part: stackHead}
	if a.side.pulls.stateOf(g.key).folded {
		head.inside = rows
		return []pullsItem{head}
	}
	return append([]pullsItem{head}, rows...)
}

// bottomUp are the lines of the list with each stack's from its lowest
// up, the order its pull requests are reviewed in, those of folded ones
// too.
func bottomUp(items []pullsItem) []pullsItem {
	var out []pullsItem
	for _, it := range items {
		out = append(out, it)
		out = append(out, it.inside...)
	}
	for i := 0; i < len(out); {
		j := i + 1
		for out[i].stack != nil && j < len(out) && out[j].stack == out[i].stack {
			j++
		}
		slices.Reverse(out[i:j])
		i = j
	}
	return out
}

// layerPR is a pull request as its stack tells of it.
func layerPR(st *proto.PRStack, l proto.PRLayer) proto.PullRequest {
	pr := proto.PullRequest{Number: l.Number, Title: l.Title, URL: l.URL, Head: l.Head, Base: st.Base, Draft: l.Draft, Checks: l.Checks, Review: l.Review}
	for i := range st.Layers {
		if i > 0 && st.Layers[i].Number == l.Number && st.Layers[i-1].State == "OPEN" {
			pr.Base = st.Layers[i-1].Head
		}
	}
	return pr
}

// linked are the open pull requests of a stack that GitHub has in it.
func linked(st *proto.PRStack) []proto.PRLayer {
	return slices.DeleteFunc(st.Open(), func(l proto.PRLayer) bool { return l.Loose })
}

// outdated are the pull requests of a stack that Update moves.
func outdated(st *proto.PRStack) []proto.PRLayer {
	return slices.DeleteFunc(st.Outdated(), func(l proto.PRLayer) bool { return l.Loose })
}

// mergeable are those of a stack that merge as they are.
func mergeable(st *proto.PRStack) []proto.PRLayer {
	s := proto.PRStack{Layers: linked(st)}
	return s.Mergeable()
}

// unopened are the branches of a stack that have no pull request, the
// lowest first, with those under them that have.
func unopened(st *proto.PRStack) (below, branches []proto.PRLayer) {
	for _, l := range st.Layers {
		switch {
		case l.Number == 0:
			branches = append(branches, l)
		case l.State == "OPEN":
			below = append(below, l)
		}
	}
	return below, branches
}

// loose tells pull requests in a stack that GitHub has them in none of.
func loose(st *proto.PRStack) bool {
	return slices.ContainsFunc(st.Layers, func(l proto.PRLayer) bool { return l.Loose })
}

// numbered lists pull requests by their numbers: #41, #42.
func numbered(numbers []int) string {
	var out []string
	for _, n := range numbers {
		out = append(out, "#"+strconv.Itoa(n))
	}
	return strings.Join(out, ", ")
}

func layerNumbers(ls []proto.PRLayer) []int {
	var out []int
	for _, l := range ls {
		out = append(out, l.Number)
	}
	return out
}

// stackWhy says why a stack needs an update, "" when it needs none.
func stackWhy(st *proto.PRStack) string {
	out := outdated(st)
	if len(out) == 0 {
		return ""
	}
	open := linked(st)
	for i, l := range open {
		if l.Behind && i > 0 {
			return locales.PrsStackBehind(open[i-1].Number, numbered(layerNumbers(open[i:])))
		}
	}
	var heads []string
	for _, l := range out {
		heads = append(heads, l.Head)
	}
	return locales.PrsStackStale(strings.Join(heads, ", "))
}

// stackRail draws the line that joins a stack's lines, past an icon that
// is between up and down from the row's top; up is left out at the top.
func stackRail(p *ui.Painter, r ui.Rect, pal *palette, top bool, up, down float32) {
	const x, w = 6 + 7 - 0.75, 1.5
	col := pal.accent.Alpha(0.38)
	if !top {
		p.Fill(ui.Rect{X: r.X + x, Y: r.Y, W: w, H: up}, col, 0)
	}
	if down > 0 && r.H > down {
		p.Fill(ui.Rect{X: r.X + x, Y: r.Y + down, W: w, H: r.H - down}, col, 0)
	}
}

// stackButton is a small button of a stack's header.
func stackButton(c *ui.Context, key, label string, primary bool, pal *palette) bool {
	b := ui.ButtonBase(c.Key(key)).Height(22).Padding(0, 9).Radius(6).AlignItems(ui.Center).Shrink(0).Label(label)
	if primary {
		b.Background(accentFace(pal, b.Hovered(), b.Pressed())).TextColor(pal.onAccent)
	} else {
		b.TextColor(pal.text)
		face(b, pal, pal.control)
	}
	b.Children(func() { ui.Text(c, label).FontSize(12).FontWeight(550).SingleLine() })
	return b.Clicked()
}

// stackHeader is a stack's first line: how many it has, the next thing it
// needs, as a button, and the rest in a menu; under it, what is wrong with
// it. A click folds it.
func (a *App) stackHeader(c *ui.Context, pal *palette, s *proto.Session, pane *proto.Pane, it pullsItem, width float32) {
	st, at := it.stack.st, it.stackAt(s, pane)
	ss := a.side.pulls.stateOf(it.stack.key)
	below, branches := unopened(st)
	open := locales.PrsStackOpenN(len(branches))
	openForm := func() { a.openStackForm(at, st) }
	link := func() { a.linkStack(at, st) }
	update := func(trunk bool) { a.askUpdateStack(at, it.stack, trunk) }
	ready := mergeable(st)
	merge := func(l proto.PRLayer) {
		pr := layerPR(st, l)
		a.askMerge(at.pane, at.dir, at.remote, at.slug, pr, nil, nil)
	}
	failed, conflict := ss.failed, ss.conflict
	if ss.at != stackTips(st) {
		failed, conflict = "", nil // of commits since changed
	}
	moved := outdated(st)
	menu := func(m *ui.Menu) {
		if n := linkedOrLoose(st); len(n) > 1 && m.Item(locales.PrsStackReview()).Chosen() {
			a.askReviewStack(s, pane, it)
		}
		if on := a.onTop(s, pane, it); on != nil && m.Item(locales.PrsStackNewTop()).Chosen() {
			on()
		}
		if len(branches) > 0 && m.Item(open).Chosen() {
			openForm()
		}
		if loose(st) && m.Item(locales.PrsStackLink()).Chosen() {
			link()
		}
		m.Separator()
		if len(linked(st)) > 0 && st.Number != 0 {
			if m.Item(locales.PrsStackUpdateMenu()).Disabled(ss.busy || len(moved) == 0).Chosen() {
				update(false)
			}
			if m.Item(locales.PrsStackUpdateTrunk(st.Base)).Disabled(ss.busy).Chosen() {
				update(true)
			}
			if m.Item(locales.PrsMergeMenu()).Disabled(ss.busy || len(ready) == 0).Chosen() {
				merge(ready[len(ready)-1])
			}
			m.Separator()
		}
		if prs := st.Open(); len(prs) > 0 && m.Item(locales.PrsOpen()).Chosen() {
			openURL(prs[len(prs)-1].URL)
		}
	}
	row := ui.Column(c).FillWidth().Padding(2, 0, 2, 0).AlignItems(ui.Stretch)
	row.Children(func() {
		head := ui.Row(c.Key("head")).Height(28).Padding(0, 4, 0, 8).Gap(6).Radius(6).AlignItems(ui.Center).Cursor(ui.CursorPointer).ContextMenu(menu)
		if head.Hovered() {
			head.Background(pal.rowHover.Alpha(0.6))
		}
		if head.Clicked() {
			ss.folded = !ss.folded
			c.Invalidate()
		}
		head.Children(func() {
			chev := ui.Icon(c, chevronIcon).Size(9, 9).TextColor(pal.textFaint).Shrink(0)
			chev.Rotate(chev.AnimateTo("turn", 90*b2f(!ss.folded), chevronTurn))
			title := locales.PrsStackOf(len(st.Layers))
			if len(below) == 0 && len(branches) == len(st.Layers) {
				title = locales.PrsStackBranches(len(branches))
			}
			ui.Text(c, title).FontSize(12.5).FontWeight(650).TextColor(pal.text).SingleLine().Ellipsis("…").MinWidth(0)
			note := ""
			switch {
			case width <= 340: // no room beside the button
			case loose(st):
				note = locales.PrsStackLoose()
			case len(ready) > 0:
				note = locales.PrsStackReady(len(ready))
			}
			if note != "" {
				ui.Text(c, note).FontSize(11.5).TextColor(pal.textFaint).SingleLine().Shrink(0)
			}
			ui.Spacer(c)
			switch {
			case ss.busy:
				ui.Spinner(c).Size(12, 12).Margin(0, 4)
			case conflict != nil:
				if stackButton(c, "ask", locales.PrsGuideAsk(), true, pal) {
					a.askStackAgent(at, *conflict)
				}
			case len(moved) > 0 && it.stack.own:
				if stackButton(c, "update", locales.PrsStackUpdate(), true, pal) {
					update(false)
				}
			case loose(st):
				if stackButton(c, "link", locales.PrsStackLink(), true, pal) {
					link()
				}
			case len(branches) > 0:
				if stackButton(c, "open", open, true, pal) {
					openForm()
				}
			case len(ready) > 0:
				label := locales.PrsStackMergeN(len(ready))
				if len(ready) == 1 {
					label = locales.PrsMergeMenu()
				}
				if stackButton(c, "merge", label, true, pal) {
					merge(ready[len(ready)-1])
				}
			}
			more := ui.ButtonBase(c.Key("more")).Size(22, 22).Radius(5).Center().TextColor(pal.textMuted).Shrink(0).
				Label(locales.PrsStackOptions()).Tooltip(locales.PrsStackOptions())
			if more.Hovered() || more.Pressed() {
				more.Background(pal.rowHover).TextColor(pal.text)
			}
			more.Children(func() { ui.Icon(c, moreIcon).Size(13, 13) })
			more.Menu(menu)
		})
		_, removed, _ := a.diffColors(c, pal)
		switch {
		case conflict != nil:
			onto := conflict.Onto
			stackSays(c, locales.PrsStackConflict(conflict.Number, onto, strings.Join(conflict.Files, ", ")), removed)
		case failed != "":
			stackSays(c, failed, removed)
		case len(moved) > 0:
			stackSays(c, stackWhy(st), pal.attention)
		}
	})
}

// stackSays is a stack's line under its header, on what it needs or what
// went wrong.
func stackSays(c *ui.Context, text string, col ui.Color) {
	ui.Text(c.Key("why"), text).FontSize(11.5).LineHeight(1.3).TextColor(col).Padding(5, 8).Radius(6).Margin(1, 6, 3, 6).
		Background(col.Alpha(0.11)).Selectable()
}

// linkedOrLoose are all of a stack's open pull requests, by their numbers,
// the lowest first.
func linkedOrLoose(st *proto.PRStack) []int { return layerNumbers(st.Open()) }

// layerState says how a pull request of a stack stands, in a word or two.
func (a *App) layerState(c *ui.Context, pal *palette, l proto.PRLayer) (string, ui.Color) {
	added, removed, _ := a.diffColors(c, pal)
	switch {
	case l.State == "MERGED":
		return locales.PrsMerged(), pal.textFaint
	case l.State == "CLOSED":
		return locales.PrsClosed(), pal.textFaint
	case l.Draft:
		return locales.PrsDraft(), pal.textFaint
	case l.Behind || l.Stale:
		return locales.PrsStackNeedsUpdate(), pal.attention
	case l.MergeState == "DIRTY":
		return locales.PrsStackConflicts(), removed
	case l.Checks == "failure":
		return "✕ " + locales.PrsChecksFailed(), removed
	case l.Checks == "pending":
		return "● " + locales.PrsChecksPending(), pal.attention
	case l.Ready():
		return "✓ " + locales.PrsStackReadyState(), added
	case l.MergeState == "BLOCKED":
		return locales.PrsStackWaiting(), pal.attention
	}
	return locales.PrsOpenState(), pal.textFaint
}

// stackLine is a line of a stack that is no pull request's row: one the
// list hasn't, a branch with no pull request, or the base.
func (a *App) stackLine(c *ui.Context, pal *palette, pane *proto.Pane, it pullsItem) {
	line := func(h, up, down float32) ui.Element {
		row := ui.Row(c).FillWidth().Height(h).Padding(0, 6).Gap(8).AlignItems(ui.Center).Radius(6)
		row.Draw(func(p *ui.Painter, r ui.Rect) { stackRail(p, r, pal, it.top, up, down) })
		return row
	}
	text := func(s string, size float32, col ui.Color) ui.Element {
		return ui.Text(c, s).FontSize(size).TextColor(col).SingleLine().Ellipsis("…").MinWidth(0)
	}
	switch it.part {
	case stackBase:
		line(24, 4, 0).Children(func() {
			ui.Icon(c, branchIcon).Size(14, 14).TextColor(pal.textFaint).Shrink(0)
			text(it.stack.st.Base, 11.5, pal.textFaint)
		})
	case stackMerged:
		line(26, 5, 21).Children(func() {
			ui.Icon(c, mergeIcon).Size(14, 14).TextColor(pal.textFaint).Shrink(0)
			text(locales.PrsStackMergedN(it.others), 12, pal.textFaint)
		})
	case stackThin:
		l := *it.layer
		row := line(26, 5, 21).Cursor(ui.CursorPointer).Tooltip(l.URL)
		if row.Hovered() {
			row.Background(pal.rowHover.Alpha(0.6))
		}
		if row.Clicked() {
			a.openPRPage(pane, it.dir, it.l.res.Remote, pullsSlug(it.l.res), layerPR(it.stack.st, l))
		}
		row.Children(func() {
			icon := prIcon
			switch {
			case l.State == "MERGED":
				icon = mergeIcon
			case l.Draft:
				icon = draftPRIcon
			}
			ui.Icon(c, icon).Size(14, 14).TextColor(pal.textFaint).Shrink(0)
			ui.Text(c, "#"+strconv.Itoa(l.Number)).FontSize(12).FontFeatures("tnum").TextColor(pal.textFaint).SingleLine().Shrink(0)
			text(l.Title, 12, pal.textFaint).Grow(1)
			if l.State != "OPEN" {
				say, col := a.layerState(c, pal, l)
				ui.Text(c, say).FontSize(11.5).TextColor(col).SingleLine().Shrink(0)
			}
		})
	case stackBranch:
		l := *it.layer
		row := line(46, 7, 25).AlignItems(ui.Start).Padding(4, 6).Tooltip(l.Worktree)
		row.Children(func() {
			ui.Icon(c, branchIcon).Size(14, 14).TextColor(pal.accent).Shrink(0).Margin(4, 0, 0, 0)
			ui.Column(c).Grow(1).MinWidth(0).AlignItems(ui.Stretch).Children(func() {
				ui.Row(c).Height(21).AlignItems(ui.Center).Children(func() { text(l.Head, 13, pal.text).FontWeight(600) })
				detail := []string{locales.PrsCommits(l.Commits)}
				if l.Unpushed {
					detail = append(detail, locales.PrsStackNotPushed())
				}
				if l.Worktree != "" {
					detail = append(detail, locales.PrsStackCheckedOut())
				}
				text(strings.Join(detail, " · "), 11.5, pal.textFaint)
			})
		})
	}
}

// onGitHub tells a list of a repository of github.com, which has stacks.
func onGitHub(res *proto.PRList) bool {
	return slices.ContainsFunc(res.Repos, func(r proto.GitHubRepo) bool {
		return r.Remote == res.Remote && strings.HasPrefix(r.URL, "https://github.com/")
	})
}

// onTopOf starts a pull request on top of a row's, nil where it can't: of
// a fork's, or of one that has another on top already.
func (a *App) onTopOf(s *proto.Session, pane *proto.Pane, it pullsItem) func() {
	if it.stack != nil {
		if !it.top {
			return nil
		}
		return a.onTop(s, pane, it)
	}
	if it.pr.CrossRepo || !onGitHub(it.l.res) {
		return nil
	}
	at, on := it.stackAt(s, pane), proto.PRLayer{Number: it.pr.Number, Head: it.pr.Head}
	return func() { a.askOnTop(at, on) }
}

// onTop starts a pull request on top of a stack, nil for one with none
// open.
func (a *App) onTop(s *proto.Session, pane *proto.Pane, it pullsItem) func() {
	ls := it.stack.st.Layers
	on := ls[len(ls)-1]
	if on.Number != 0 && on.State != "OPEN" {
		return nil
	}
	at := it.stackAt(s, pane)
	return func() { a.askOnTop(at, on) }
}

// askOnTop asks the name of a branch on top of on's, and starts a session
// on it, in a worktree of its own: its pull request, once made, goes on
// top of on's.
func (a *App) askOnTop(at stackAt, on proto.PRLayer) {
	name := on.Head
	if on.Number != 0 {
		name = "#" + strconv.Itoa(on.Number)
	}
	a.askName(locales.PrsStackNewTopTitle(name), locales.PrsStackNewTopDetail(on.Head), locales.GitBranchName(), "", locales.NewSessionStart(), func(branch string) {
		s, h := a.session(at.session), a.hostOf(at.pane)
		if s == nil || h.cl == nil {
			return
		}
		p := proto.CreateParams{Project: s.Project, After: s.ID, Dir: at.root, Cols: s.Cols, Rows: s.Rows, Worktree: branch, Base: on.Head, StackOn: on.Head}
		if at.dir != "" {
			p.Dir = at.dir
		}
		if on.Number == 0 {
			a.createThen(h, p, p.Project, true, nil)
			return
		}
		a.toast(locales.PrsFetching(on.Number))
		cl := h.cl
		go func() {
			var got proto.PRFetched
			err := cl.Call("pr.fetch", proto.PRFetchParams{Pane: prPane(at.pane, at.dir), Dir: at.dir, Remote: at.remote, Number: on.Number, Head: on.Head}, &got)
			a.update(func() {
				if err != nil {
					a.toast(locales.PrsFetchFailed(err.Error()))
					return
				}
				p.Base = got.Base
				a.createThen(h, p, p.Project, true, nil)
			})
		}()
	})
}

// stackCall does method on a stack, marked busy under key meanwhile; then
// runs with its error, before the list is read anew.
func (a *App) stackCall(at stackAt, key, method string, p, out any, then func(ss *stackState, err error)) {
	h := a.hostOf(at.pane)
	cl := h.cl
	if cl == nil {
		a.toast(locales.HostNotConnected(h.label()))
		return
	}
	ss := a.side.pulls.stateOf(key)
	if ss.busy {
		return
	}
	ss.busy = true
	go func() {
		err := cl.Call(method, p, out)
		a.update(func() {
			ss.busy = false
			then(ss, err)
			a.side.pulls.stale(h, at.dir)
			if g := a.side.pulls.page; g != nil && g.pane == at.pane {
				a.fetchPRPage(g)
			}
		})
	}()
}

// linkStack makes GitHub's stack of a chain of pull requests.
func (a *App) linkStack(at stackAt, st *proto.PRStack) {
	p := proto.PRStackLinkParams{Pane: prPane(at.pane, at.dir), Dir: at.dir, Remote: at.remote, Numbers: linkedOrLoose(st)}
	tips := stackTips(st)
	a.stackCall(at, a.stackKey(at, st), "pr.stack.link", p, nil, func(ss *stackState, err error) {
		ss.at, ss.failed, ss.conflict = tips, "", nil
		if err != nil {
			ss.failed = locales.PrsStackLinkFailed(err.Error())
			return
		}
		a.toast(locales.PrsStackLinked())
	})
}

func (a *App) stackKey(at stackAt, st *proto.PRStack) string {
	return draftsKey(a.hostOf(at.pane), at.slug) + "\x00" + st.Layers[0].Head
}

// askUpdateStack updates a stack, once the user says so for one that isn't
// theirs, whose branches it pushes to.
func (a *App) askUpdateStack(at stackAt, g *stackGroup, trunk bool) {
	st := *g.st
	run := func() { a.updateStack(at, &st, trunk) }
	if g.own {
		run()
		return
	}
	var heads []string
	for _, l := range linked(&st) {
		heads = append(heads, l.Head)
	}
	a.confirm = &confirmation{open: true, title: locales.PrsStackNotYours(), detail: locales.PrsStackNotYoursDetail(strings.Join(heads, ", ")),
		action: locales.PrsStackUpdateMenu(), run: run}
}

// updateStack has kerod put each of a stack's branches back on the one
// below, the lowest on its base too with trunk, and push them. Without
// gh's stack extension there, it offers to install it.
func (a *App) updateStack(at stackAt, st *proto.PRStack, trunk bool) {
	p := proto.PRStackUpdateParams{PRStackParams: proto.PRStackParams{Pane: prPane(at.pane, at.dir), Dir: at.dir, Remote: at.remote, Number: linked(st)[0].Number}, Trunk: trunk}
	tips, key := stackTips(st), a.stackKey(at, st)
	var res proto.PRStackUpdated
	a.stackCall(at, key, "pr.stack.update", p, &res, func(ss *stackState, err error) {
		ss.at, ss.failed, ss.conflict = tips, "", nil
		switch {
		case err != nil:
			ss.failed = locales.PrsStackFailed(err.Error())
			a.toast(ss.failed)
		case res.NoTool:
			a.askStackTool(at, st, trunk)
		case res.Conflict != nil:
			ss.conflict = res.Conflict
			a.toast(locales.PrsStackConflict(res.Conflict.Number, res.Conflict.Onto, strings.Join(res.Conflict.Files, ", ")))
		case len(res.Pushed) > 0:
			a.toast(locales.PrsStackUpdated(strings.Join(res.Pushed, ", ")))
		default:
			a.toast(locales.PrsStackCurrent())
		}
	})
}

// askStackTool offers to install gh's stack extension, then update, or to
// go to GitHub, which rebases a stack on its page.
func (a *App) askStackTool(at stackAt, st *proto.PRStack, trunk bool) {
	url := linked(st)[0].URL
	a.confirm = &confirmation{open: true, title: locales.PrsStackToolTitle(), detail: locales.PrsStackToolDetail(a.hostOf(at.pane).label()),
		action: locales.CommonInstall(), alt: locales.PrsOpen(), altRun: func() { openURL(url) },
		run: func() {
			p := proto.PRStackUpdateParams{PRStackParams: proto.PRStackParams{Pane: prPane(at.pane, at.dir), Dir: at.dir}, Op: "install"}
			a.stackCall(at, a.stackKey(at, st), "pr.stack.update", p, nil, func(ss *stackState, err error) {
				if err != nil {
					ss.at, ss.failed = stackTips(st), locales.PrsStackFailed(err.Error())
					return
				}
				a.defer_(func() { a.updateStack(at, st, trunk) })
			})
		}}
}

// stackPrompt is what an agent is asked of an update that met a conflict.
func stackPrompt(cf proto.PRStackConflict) string {
	n := strconv.Itoa(cf.Number)
	return "Updating the stack of pull request #" + n + " meets a conflict: its commits on " + cf.Head + " conflict with " + cf.Onto + " in " + strings.Join(cf.Files, ", ") +
		". Nothing was changed or pushed. Commit your work first, then run kero pr stack update " + n + " --keep, which leaves the conflict in a worktree of its own and prints its folder. " +
		"Resolve it there so that both changes keep what they mean to do, git add the files, and run kero pr stack update --continue. " +
		"If you can't tell what is right, run kero pr stack update --abort and ask me."
}

// askStackAgent gives a conflict to the agent in the worktree of the branch
// it is of, or starts one there, else in the pane's folder.
func (a *App) askStackAgent(at stackAt, cf proto.PRStackConflict) {
	h, s := a.hostOf(at.pane), a.session(at.session)
	if s == nil {
		return
	}
	dir := at.root
	if at.dir != "" {
		dir = at.dir
	}
	if st := a.stackOf(h, at.dir, at.slug, cf.Number); st != nil {
		for _, l := range st.Layers {
			if l.Number == cf.Number && l.Worktree != "" {
				dir = l.Worktree
			}
		}
	}
	prompt := stackPrompt(cf)
	for i := range a.st.Sessions {
		o := &a.st.Sessions[i]
		if a.hostOf(o.ID) != h || o.Review != nil {
			continue
		}
		for _, p := range o.Panes {
			if p.Agent != "" && p.Git != nil && sameHostPath(p.Git.Root, dir) {
				a.sendPrompt(p.ID, prompt)
				a.toast(locales.GitSentToAgent(p.Agent))
				return
			}
		}
	}
	setup := a.reviewSetup(at.slug)
	a.createThen(h, proto.CreateParams{Project: s.Project, After: s.ID, Dir: dir, Cols: s.Cols, Rows: s.Rows, Name: "#" + strconv.Itoa(cf.Number),
		Command: reviewArgs(setup.Command, prompt, proto.PullRequest{Number: cf.Number, Head: cf.Head}, "")}, s.Project, true, nil)
}

// stackOf is the stack a pull request is in, as the page or the lists know
// it, nil for none.
func (a *App) stackOf(h *host, dir, slug string, number int) *proto.PRStack {
	ps := &a.side.pulls
	has := func(st *proto.PRStack) bool {
		return slices.ContainsFunc(st.Layers, func(l proto.PRLayer) bool { return l.Number == number && number != 0 })
	}
	l := &ps.pullsList
	if dir != "" {
		l = ps.section(h, dir)
	}
	if l.res != nil && strings.EqualFold(pullsSlug(l.res), slug) {
		for i := range l.res.Stacks {
			if st := &l.res.Stacks[i]; has(st) {
				return st
			}
		}
	}
	if g := ps.page; g != nil && g.dir == dir && strings.EqualFold(g.repoSlug(), slug) && g.acts.st != nil && g.acts.st.Stack != nil && has(g.acts.st.Stack) {
		return g.acts.st.Stack
	}
	return nil
}

// stackNote tells a review's agent of the stack its pull request is in.
func stackNote(st *proto.PRStack, number int) string {
	var below, above []string
	at := &below
	for _, l := range st.Open() {
		if l.Number == number {
			at = &above
			continue
		}
		*at = append(*at, "#"+strconv.Itoa(l.Number)+" \""+l.Title+"\"")
	}
	out := "It is part of a stack of pull requests, each of which goes into the branch of the one below."
	if len(below) > 0 {
		out += " Below it, from the bottom up: " + strings.Join(below, ", ") + "."
	}
	if len(above) > 0 {
		out += " On top of it: " + strings.Join(above, ", ") + "."
	}
	return out + " Review only what this one changes, and read the others where it depends on them."
}

// stackReviewNote has a review's agent review a stack, of whose pull
// requests the prompt names the top one.
func stackReviewNote(st *proto.PRStack) string {
	var b strings.Builder
	b.WriteString("It is the top of a stack of pull requests, each of which goes into the branch of the one below. Review all of them the same way, from the bottom up, each by its own changes alone:\n")
	base := st.Base
	for _, l := range st.Open() {
		b.WriteString("- #" + strconv.Itoa(l.Number) + " \"" + l.Title + "\" (" + l.URL + "), of " + l.Head + " into " + base + "\n")
		base = l.Head
	}
	b.WriteString("\nWrite each comment, and a summary, on the pull request whose change it is about, with --pr <number> (as kero pr comment --pr " +
		strconv.Itoa(st.Open()[0].Number) + "), on lines of that pull request's own head. Where one above fixes what one below gets wrong, say so on the one below.")
	return b.String()
}

// askReviewStack opens the prompt of a review of a whole stack by one
// agent, in a worktree of the top pull request.
func (a *App) askReviewStack(s *proto.Session, pane *proto.Pane, it pullsItem) {
	st := it.stack.st
	open := st.Open()
	top := layerPR(st, open[len(open)-1])
	for _, pr := range it.l.res.PRs {
		if pr.Number == top.Number {
			top = pr
		}
	}
	slug := pullsSlug(it.l.res)
	a.askReview(s, pane, it.dir, it.l.res.Remote, slug, top, reviewWorktree)
	w := a.prReview
	w.stack = layerNumbers(open)
	w.template = a.reviewSetup(slug).Prompt + "\n\n" + stackReviewNote(st)
	w.prompt = fillReview(w.template, w.pr, w.ticket)
}

// stackPlace is where the page's pull request is in its stack, from 1 at
// the bottom, and how many it has; 0 for none.
func (g *prPage) stackPlace() (at, of int) {
	if g.acts.st == nil || g.acts.st.Stack == nil {
		return 0, 0
	}
	ls := g.acts.st.Stack.Layers
	return 1 + slices.IndexFunc(ls, func(l proto.PRLayer) bool { return l.Number == g.pr.Number }), len(ls)
}

// stackStrip is the stack a page's pull request is in, under its title:
// each pull request and how it stands, which a click goes to.
func (a *App) stackStrip(c *ui.Context, pal *palette, pane *proto.Pane, g *prPage) {
	if _, of := g.stackPlace(); of < 2 {
		return
	}
	st := g.acts.st.Stack
	ui.Column(c.Key("stack")).Margin(2, 0).Padding(4).Radius(8).AlignItems(ui.Stretch).InsetShadow(0, 0, 0, 1, pal.text.Alpha(0.1)).Children(func() {
		for i := len(st.Layers) - 1; i >= 0; i-- {
			l := st.Layers[i]
			row := ui.Row(c.Key(l.Number)).Height(26).Padding(0, 6).Gap(7).Radius(5).AlignItems(ui.Center).Label("#" + strconv.Itoa(l.Number) + " " + l.Title)
			this := l.Number == g.pr.Number
			row.Draw(func(p *ui.Painter, r ui.Rect) { stackRail(p, r, pal, i == len(st.Layers)-1, 5, 21) })
			if this {
				row.Background(pal.accent.Alpha(0.1))
			} else {
				row.Cursor(ui.CursorPointer)
				if row.Hovered() {
					row.Background(pal.rowHover)
				}
				if row.Clicked() {
					a.defer_(func() { a.openPRPage(pane, g.dir, g.remote, g.repoSlug(), layerPR(st, l)) })
				}
			}
			row.Children(func() {
				icon, col := prIcon, pal.accent
				switch {
				case l.State == "MERGED":
					icon, col = mergeIcon, pal.textFaint
				case l.Draft:
					icon, col = draftPRIcon, pal.textFaint
				}
				fg, weight := pal.textMuted, 450
				if this {
					fg, weight = pal.text, 600
				}
				ui.Icon(c, icon).Size(14, 14).TextColor(col).Shrink(0)
				ui.Text(c, "#"+strconv.Itoa(l.Number)).FontSize(12).FontFeatures("tnum").TextColor(pal.textFaint).SingleLine().Shrink(0)
				ui.Text(c, l.Title).FontSize(12.5).FontWeight(weight).TextColor(fg).SingleLine().Ellipsis("…").MinWidth(0).Grow(1)
				say, sc := a.layerState(c, pal, l)
				ui.Text(c, say).FontSize(11.5).FontWeight(550).TextColor(sc).SingleLine().Shrink(0)
			})
		}
		base := ui.Row(c.Key("base")).Height(22).Padding(0, 6).Gap(7).AlignItems(ui.Center)
		base.Draw(func(p *ui.Painter, r ui.Rect) { stackRail(p, r, pal, false, 3, 0) })
		base.Children(func() {
			ui.Icon(c, branchIcon).Size(14, 14).TextColor(pal.textFaint).Shrink(0)
			ui.Text(c, st.Base).FontSize(11.5).TextColor(pal.textFaint).SingleLine().Ellipsis("…").MinWidth(0)
		})
	})
}
