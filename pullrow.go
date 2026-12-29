package main

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"kero/internal/proto"

	"kero/locales"
)

// The Review view's rows: a pull request with its dates, its checks and
// how it is reviewed, and under them the user's own review of it, the
// agents that work on it and the draft's comments, a click away.

// pullsItem is a line of the Review view's list: a pull request, an
// additional directory's header, the header of the reviews whose pull
// requests the list hasn't, or a note of why it has none.
type pullsItem struct {
	dir string // the additional directory, "" for the pane's list
	l   *pullsList
	pr  *proto.PullRequest
	// listed tells a pull request of the list from one that is only known
	// by its review: its number, title and URL alone.
	listed bool
	review prRowReview
	head   bool
	others int // how many reviews the header of those not listed is of
	note   string
	failed bool // the note is of a refresh that failed, over the list kept
	busy   bool
	// stack is the stack a line is of (stack_view.go): with pr its pull
	// request's row, else what part says.
	stack *stackGroup
	part  stackPart
	layer *proto.PRLayer
	top   bool // nothing of the stack is above it
	// inside are the rows of a stack folded to its header.
	inside []pullsItem
}

// draftMark is how a draft review stands, for the list: ready for the
// user to read and post, still being written by its agent, or the user's.
type draftMark int

const (
	draftNone draftMark = iota // no draft, or one with nothing in it
	draftReady
	draftReviewing
	draftOwn
)

// prRowReview is the reviewing of a pull request under way in Kero.
type prRowReview struct {
	agents []reviewAgent
	draft  proto.PRReviewDraft
	mark   draftMark
}

// markOf is how a draft review stands. One whose agent's session closed
// is as ready as it gets.
func (a *App) markOf(dr proto.PRReviewDraft) draftMark {
	if len(dr.Comments) == 0 && strings.TrimSpace(dr.Summary) == "" {
		return draftNone
	}
	if dr.Agent == "" {
		return draftOwn
	}
	if p := a.draftAgent(dr); p != nil && (preparing(p) || p.Status == proto.Working || p.Status == proto.Waiting) {
		return draftReviewing
	}
	return draftReady
}

// preparing tells a review's pane whose worktree is still being made, before
// its agent starts.
func preparing(p *proto.Pane) bool { return p.Launch != nil && p.Launch.Phase == proto.SetupRunning }

// rowReviews are the reviews under way in a repository, the pane's or
// dir's, by their pull requests' numbers.
func (a *App) rowReviews(h *host, dir, slug string) map[int]prRowReview {
	out := map[int]prRowReview{}
	if slug == "" {
		return out
	}
	for _, ra := range a.reviewAgents(h, dir, slug) {
		r := out[ra.number]
		r.agents = append(r.agents, ra)
		out[ra.number] = r
	}
	for n, dr := range a.side.pulls.drafts[draftsKey(h, slug)] {
		r := out[n]
		r.draft, r.mark = dr, a.markOf(dr)
		// A review asked of an agent already there, in a session that wasn't
		// started for it.
		if s := a.draftSession(dr); s != nil && !slices.ContainsFunc(r.agents, func(ra reviewAgent) bool { return ra.session != nil && ra.session.ID == s.ID }) {
			i := slices.IndexFunc(r.agents, func(ra reviewAgent) bool { return ra.session == nil })
			if i < 0 {
				i = len(r.agents)
			}
			r.agents = slices.Insert(r.agents, i, reviewAgent{number: n, session: s})
		}
		out[n] = r
	}
	return out
}

// pullsItems are the lines of the list: the pane's repository's pull
// requests, then a section of each directory's, in the order added, each
// followed by the reviews of pull requests it hasn't. A directory of a
// repository listed already shows no section.
func (a *App) pullsItems(h *host, dirs []string) []pullsItem {
	ps := &a.side.pulls
	var items []pullsItem
	add := func(dir string, l *pullsList) {
		res := l.res
		switch {
		case res == nil && l.err != "":
			items = append(items, pullsItem{dir: dir, l: l, note: l.err})
			return
		case res == nil:
			items = append(items, pullsItem{dir: dir, l: l, busy: true})
			return
		case res.Error != "":
			items = append(items, pullsItem{dir: dir, l: l, note: res.Error})
		case l.err != "":
			items = append(items, pullsItem{dir: dir, l: l, note: l.err, failed: true})
		case len(res.PRs) == 0 && !slices.ContainsFunc(res.Stacks, a.branchStack):
			items = append(items, pullsItem{dir: dir, l: l, note: locales.PrsNone()})
		}
		reviews := a.rowReviews(h, dir, pullsSlug(res))
		// A stack shows where the first of its pull requests would, and one of
		// branches alone, which someone works on, above the list.
		in := map[int]int{}
		for i := range res.Stacks {
			if a.branchStack(res.Stacks[i]) {
				items = append(items, a.stackItems(h, dir, l, i, reviews)...)
			}
			for _, la := range res.Stacks[i].Layers {
				if la.Number != 0 {
					in[la.Number] = i
				}
			}
		}
		shown := map[int]bool{}
		for i := range res.PRs {
			pr := &res.PRs[i]
			if at, ok := in[pr.Number]; ok {
				if !shown[at] {
					shown[at] = true
					items = append(items, a.stackItems(h, dir, l, at, reviews)...)
				}
				continue
			}
			items = append(items, pullsItem{dir: dir, l: l, pr: pr, listed: true, review: reviews[pr.Number]})
			delete(reviews, pr.Number)
		}
		var others []pullsItem
		for n, r := range reviews {
			// Not an agent's session alone that has nothing to show for it, as
			// one that reviewed a pull request closed since.
			if r.mark == draftNone && !slices.ContainsFunc(r.agents, func(ra reviewAgent) bool { return ra.session == nil || ra.session.Review != nil }) {
				continue
			}
			others = append(others, pullsItem{dir: dir, l: l, pr: a.unlistedPR(res, n, r), review: r})
		}
		if len(others) > 0 {
			slices.SortFunc(others, func(x, y pullsItem) int { return cmp.Compare(y.pr.Number, x.pr.Number) })
			items = append(items, pullsItem{dir: dir, l: l, others: len(others)})
			items = append(items, others...)
		}
	}
	add("", &ps.pullsList)
	shown := map[string]bool{}
	if slug := pullsSlug(ps.res); slug != "" {
		shown[strings.ToLower(slug)] = true
	}
	for _, dir := range dirs {
		l := ps.section(h, dir)
		slug := strings.ToLower(pullsSlug(l.res))
		if slug != "" && shown[slug] {
			continue
		}
		shown[slug] = slug != ""
		items = append(items, pullsItem{dir: dir, l: l, head: true})
		add(dir, l)
	}
	return items
}

// unlistedPR is what is known of a pull request the list hasn't, as one
// closed, or filtered out, from its review.
func (a *App) unlistedPR(res *proto.PRList, number int, r prRowReview) *proto.PullRequest {
	pr := &proto.PullRequest{Number: number, Title: r.draft.Title}
	if pr.Title == "" && len(r.agents) > 0 && r.agents[0].session != nil {
		// Named after the pull request (reviewName), whose number shows.
		pr.Title = strings.TrimPrefix(r.agents[0].session.DisplayName(a.set.SessionName), "#"+strconv.Itoa(number)+" ")
	}
	for _, repo := range res.Repos {
		if repo.Remote == res.Remote {
			pr.URL = repo.URL + "/pull/" + strconv.Itoa(number)
		}
	}
	return pr
}

// pullsList shows the lines of the list, in one scroll.
func (a *App) pullsList(c *ui.Context, pal *palette, s *proto.Session, pane *proto.Pane, items []pullsItem, width float32) {
	ls := &a.side.pulls.list
	ls.Key = func(i int) any {
		it := items[i]
		switch {
		case it.part != stackRow:
			return it.key()
		case it.head:
			return "head\x00" + it.dir
		case it.others > 0:
			return "others\x00" + it.dir
		case it.pr != nil:
			return it.dir + "\x00" + strconv.Itoa(it.pr.Number)
		}
		return "note\x00" + it.dir
	}
	ui.List(c.Key("prs"), ls, len(items), func(i int) {
		it := items[i]
		switch {
		case it.part == stackHead:
			a.stackHeader(c, pal, s, pane, it, width)
		case it.part != stackRow:
			a.stackLine(c, pal, pane, it)
		case it.head:
			a.sectionHeader(c, pal, s, a.hostOf(pane.ID), it.dir, it.l)
		case it.others > 0:
			ui.Row(c).FillWidth().Padding(10, 6, 2, 6).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, locales.PrsUnlisted()).FontSize(11.5).FontWeight(600).TextColor(pal.textFaint).SingleLine().Ellipsis("…").MinWidth(0)
				ui.Text(c, strconv.Itoa(it.others)).FontSize(11.5).FontFeatures("tnum").TextColor(pal.textFaint).SingleLine().Shrink(0)
			})
		case it.pr != nil:
			a.pullRow(c, pal, s, pane, it, width)
		case it.busy:
			ui.Row(c).Padding(6, 12, 6, 12).Children(func() { ui.Spinner(c).Size(12, 12) })
		default:
			note := ui.Text(c, it.note).FontSize(12).TextColor(pal.textFaint).LineHeight(1.35).Padding(4, 12, 8, 12).Selectable()
			if it.failed {
				_, removed, _ := a.diffColors(c, pal)
				note.TextColor(removed)
			}
		}
	}).Grow(1).MinHeight(0).Padding(0, 6, 16, 6)
}

// pageShown tells the pull request whose page the session's viewer shows.
func (a *App) pageShown(s *proto.Session, pane *proto.Pane, it pullsItem) bool {
	g, v := a.side.pulls.page, a.viewOf(s)
	return g != nil && v != nil && v.kind == sideReview && g.of(pane, it.dir, pullsSlug(it.l.res), it.pr.Number)
}

// openReview shows an item's draft review: its comments, or, of one with
// a summary alone, the page, which has it.
func (a *App) openReview(pane *proto.Pane, it pullsItem) {
	open := a.openPRComments
	if len(it.review.draft.Comments) == 0 {
		open = a.openPRPage
	}
	open(pane, it.dir, it.l.res.Remote, pullsSlug(it.l.res), *it.pr)
}

// reviewsReady says how many reviews wait for the user, of all the list
// has, and opens the next one's comments, after the one shown, round.
func (a *App) reviewsReady(c *ui.Context, pal *palette, s *proto.Session, pane *proto.Pane, items []pullsItem) {
	var ready []pullsItem
	next := 0
	for _, it := range bottomUp(items) {
		if it.pr == nil || it.review.mark != draftReady {
			continue
		}
		ready = append(ready, it)
		if a.pageShown(s, pane, it) {
			next = len(ready)
		}
	}
	if len(ready) == 0 {
		return
	}
	say, open := locales.PrsReviewsReady(len(ready)), locales.PrsOpenNext()
	if len(ready) == 1 {
		open = locales.CommonOpen()
	}
	b := ui.ButtonBase(c.Key("ready")).Height(28).Padding(0, 8, 0, 9).Gap(6).Radius(7).AlignItems(ui.Center).Justify(ui.Start).
		TextColor(pal.accent).Label(say+" · "+open).InsetShadow(0, 0, 0, 1, pal.accent.Alpha(0.4))
	b.Background(pal.accent.Alpha(0.12 + 0.06*b2f(b.Hovered() || b.Pressed())))
	b.Children(func() {
		ui.Text(c, "✓").FontSize(12).FontWeight(700).SingleLine().Shrink(0)
		ui.Text(c, say).FontSize(12).FontWeight(600).SingleLine().Ellipsis("…").MinWidth(0).Grow(1)
		ui.Text(c, open).FontSize(12).FontWeight(500).SingleLine().Shrink(0)
		ui.Icon(c, chevronIcon).Size(9, 9).Shrink(0)
	})
	if b.Clicked() {
		a.openReview(pane, ready[next%len(ready)])
	}
}

// The room a row leaves its text: the sidebar's width less pullRowInset, the
// list's and the row's padding, and the icon with its gap.
const (
	pullRowInset = 46
	chipGap      = 6
	chipPad      = 6
	chipIcon     = 10
	chipIconX    = 3 // between a chip's text and its icons
)

// prChip is a pull request's draft, checks, reviews or the user's own
// review, each a pill of its own: as words side by side, ✓ Checks and
// Approved read as one.
type prChip struct {
	text  string
	icons []*ui.SVG
	col   ui.Color
	tip   string
	own   bool // the user's own review, which a ring sets apart
}

func (ch prChip) weight() int {
	if ch.own {
		return 650
	}
	return 550
}

// chipColors are the colors of chips: what passed or approves, what
// failed or blocks, what waits, and what does neither.
type chipColors struct{ ok, bad, wait, muted, faint ui.Color }

// prChips are a pull request's chips, for viewer, who gh is signed in as.
func prChips(pr proto.PullRequest, viewer string, col chipColors) []prChip {
	var out []prChip
	if pr.Draft {
		out = append(out, prChip{text: locales.PrsDraft(), col: col.faint})
	}
	switch pr.Checks {
	case "success":
		out = append(out, prChip{text: "✓ " + locales.PrsChecksPassed(), col: col.ok})
	case "failure":
		out = append(out, prChip{text: "✕ " + locales.PrsChecksFailed(), col: col.bad})
	case "pending":
		out = append(out, prChip{text: "● " + locales.PrsChecksPending(), col: col.wait})
	}
	// Those whose review stands; the tooltip has them all.
	n := 0
	var who []string
	var own proto.PRReviewer
	for _, r := range pr.Reviewers {
		if r.State != "DISMISSED" {
			n++
		}
		if viewer != "" && strings.EqualFold(r.Login, viewer) {
			own = r
		}
		who = append(who, r.Login+" · "+reviewStateText(r.State))
	}
	switch {
	case n > 0:
		ch := prChip{text: locales.PrsReviewCount(n), col: col.muted, tip: strings.Join(who, "\n")}
		switch pr.Review {
		case "APPROVED":
			ch.text, ch.col = "✓ "+ch.text, col.ok
		case "CHANGES_REQUESTED":
			ch.text, ch.col = "✕ "+ch.text, col.bad
		}
		out = append(out, ch)
	// A kerod from before Reviewers has GitHub's decision alone.
	case pr.Review == "APPROVED":
		out = append(out, prChip{text: locales.PrsApproved(), col: col.ok})
	case pr.Review == "CHANGES_REQUESTED":
		out = append(out, prChip{text: locales.PrsChangesRequested(), col: col.bad})
	}
	you := prChip{text: locales.PrsYou(), own: true}
	switch own.State {
	case "APPROVED":
		you.text, you.col, you.tip = you.text+" ✓", col.ok, locales.PrsYouApproved()
	case "CHANGES_REQUESTED":
		you.text, you.col, you.tip = you.text+" ✕", col.bad, locales.PrsYouRequested()
	case "COMMENTED":
		you.icons, you.col, you.tip = []*ui.SVG{commentIcon}, col.muted, locales.PrsYouCommented()
	default:
		return out
	}
	if own.Outdated {
		you.icons, you.col, you.tip = append(you.icons, reloadIcon), col.wait, you.tip+" "+locales.PrsYouOutdated()
	}
	return append(out, you)
}

// reviewStateText names a review's state.
func reviewStateText(state string) string {
	switch state {
	case "APPROVED":
		return locales.PrsApproved()
	case "CHANGES_REQUESTED":
		return locales.PrsChangesRequested()
	case "DISMISSED":
		return locales.PrsDismissed()
	}
	return locales.PrsCommented()
}

// prDates are when a pull request was opened and last changed, unix
// seconds, as short as they read, and in full.
func prDates(created, updated int64, now time.Time) (short, full []string) {
	const day = 24 * time.Hour
	add := func(sec int64, say func(string) string) {
		t := time.Unix(sec, 0).In(now.Location())
		at := t.Format("Jan 2, 2006")
		switch d := now.Sub(t); {
		case d < time.Minute:
			at = locales.AgoNow()
		case d < 7*day:
			at = locales.AgoPast(ago(sec*1000, now))
		case t.Year() == now.Year():
			at = t.Format("Jan 2")
		}
		short, full = append(short, say(at)), append(full, say(t.Format("2006-01-02 15:04")))
	}
	// An older kerod tells no creation.
	if created > 0 {
		add(created, locales.PrsCreatedAt)
	}
	add(updated, locales.PrsUpdatedAt)
	return short, full
}

// pullRow is a pull request: its number and title; its author, its
// branches and Review; its dates and its chips; then its review in Kero, the agents
// at it and its draft's comments. A click opens its page, or the comments
// of a review that is ready, which marks the row.
func (a *App) pullRow(c *ui.Context, pal *palette, s *proto.Session, pane *proto.Pane, it pullsItem, width float32) {
	pr, res, rv := *it.pr, it.l.res, it.review
	slug, ready := pullsSlug(res), rv.mark == draftReady
	row := ui.Row(c).FillWidth().Padding(6, 6, 6, 6).Gap(8).AlignItems(ui.Start).Radius(6).Cursor(ui.CursorPointer).Tooltip(pr.URL)
	switch {
	case a.pageShown(s, pane, it):
		row.Background(pal.rowHover)
	case row.Hovered():
		row.Background(pal.rowHover.Alpha(0.6))
	case ready:
		row.Background(pal.accent.Alpha(0.07))
	}
	if ready || it.stack != nil {
		row.Draw(func(p *ui.Painter, r ui.Rect) {
			if ready {
				p.Fill(ui.Rect{X: r.X, Y: r.Y + 6, W: 3, H: r.H - 12}, pal.accent, 1.5)
			}
			if it.stack != nil {
				stackRail(p, r, pal, it.top, 8, 26)
			}
		})
	}
	page := func() { a.openPRPage(pane, it.dir, res.Remote, slug, pr) }
	launch := func(mode string) { a.askReview(s, pane, it.dir, res.Remote, slug, pr, mode) }
	var agent *proto.Session
	if len(rv.agents) > 0 {
		agent = rv.agents[0].session
	}
	row.ContextMenu(func(m *ui.Menu) {
		if len(rv.draft.Comments) > 0 && m.Item(locales.PrsOpenComments()).Chosen() {
			a.openReview(pane, it)
		}
		if agent != nil {
			id := agent.ID
			if m.Item(locales.PrsOpenAgent()).Chosen() {
				a.selectSession(id)
			}
		}
		if it.listed {
			m.Separator()
			reviewItems(m, it.dir, launch)
			a.pullRowActions(m, pane, it.dir, res.Remote, slug, pr, it.stack != nil && it.stack.st.Number != 0)
			if on := a.onTopOf(s, pane, it); on != nil {
				m.Separator()
				if m.Item(locales.PrsStackNewTop()).Chosen() {
					on()
				}
			}
			m.Separator()
			checkoutItems(m, a.hostOf(pane.ID), it.dir, func(here bool) { a.checkoutPR(s, pane, it.dir, res.Remote, pr, here) })
		} else if m.Item(locales.PrsOpenPage()).Chosen() {
			page()
		}
		m.Separator()
		if m.Item(locales.PrsOpen()).Chosen() {
			openURL(pr.URL)
		}
		if m.Item(locales.PrsCopyLink()).Chosen() {
			c.WriteClipboard(pr.URL)
		}
	})
	if row.Clicked() {
		switch {
		case ready:
			a.openReview(pane, it)
		case !it.listed && agent != nil:
			a.selectSession(agent.ID)
		default:
			page()
		}
	}
	row.Children(func() {
		icon, col := prIcon, pal.accent
		if pr.Draft {
			icon, col = draftPRIcon, pal.textFaint
		}
		ui.Icon(c, icon).Size(14, 14).TextColor(col).Shrink(0).Margin(4, 0, 0, 0)
		ui.Column(c).Grow(1).MinWidth(0).Gap(4).AlignItems(ui.Stretch).Children(func() {
			ui.Row(c).Height(22).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "#"+strconv.Itoa(pr.Number)).FontSize(12.5).FontFeatures("tnum").TextColor(pal.textFaint).SingleLine().Shrink(0)
				title := ui.Text(c, pr.Title).FontSize(13).FontWeight(600).TextColor(pal.text).SingleLine().Ellipsis("…").MinWidth(0).Grow(1)
				if !it.listed {
					title.TextColor(pal.textMuted)
				}
				if row.Hovered() {
					iconButton(c, "open", linkIcon, locales.PrsOpen(), pal, func() { openURL(pr.URL) })
				}
			})
			if it.listed {
				a.pullMeta(c, pal, pr, res.Viewer, it.stack != nil, width-pullRowInset, func() {
					if len(rv.agents) == 0 && rv.mark == draftNone {
						// Taller than the line, it reaches into the gaps around it.
						ui.Box(c.Key("review")).Margin(-3, 0).Shrink(0).Children(func() { a.reviewButton(c, pal, it.dir, launch) })
					}
				})
			}
			for _, ra := range rv.agents {
				a.agentLine(c, pal, s, pane, it, ra)
			}
			if rv.mark != draftNone {
				a.commentsLine(c, pal, pane, it)
			}
		})
	})
}

// pullMeta is a pull request's author and branches, with its actions at
// their right, then its dates with its chips at their right: the dates one
// under the other where room hasn't both whole on a line, and the chips
// under the dates where it hasn't them beside those either.
func (a *App) pullMeta(c *ui.Context, pal *palette, pr proto.PullRequest, viewer string, inStack bool, room float32, actions func()) {
	added, removed, _ := a.diffColors(c, pal)
	chips := prChips(pr, viewer, chipColors{ok: added, bad: removed, wait: pal.attention, muted: pal.textMuted, faint: pal.textFaint})
	head := pr.Head
	if pr.CrossRepo && pr.HeadOwner != "" {
		head = pr.HeadOwner + ":" + pr.Head
	}
	// A stack's line shows what it goes into.
	if !inStack {
		head += " → " + pr.Base
	}
	ui.Row(c.Key("meta")).Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Text(c, pr.Author+" · "+head).FontSize(11.5).TextColor(pal.textFaint).SingleLine().Ellipsis("…").MinWidth(0).Grow(1)
		actions()
	})
	measure := func(s string, size float32, weight int) float32 {
		w, _ := c.MeasureText(0, ui.Span{Text: s, Size: size, Weight: weight})
		return w
	}
	short, full := prDates(pr.Created, pr.Updated, c.Now())
	dates, stacked := strings.Join(short, " · "), strings.Join(short, "\n")
	wide, narrow := measure(dates, 11.5, 0), float32(0)
	for _, d := range short {
		narrow = max(narrow, measure(d, 11.5, 0))
	}
	// Half a pixel for each piece the layout may round up.
	beside := float32(len(chips)+1) / 2
	for _, ch := range chips {
		beside += chipGap + 2*chipPad + measure(ch.text, 11, ch.weight()) + float32(len(ch.icons)*(chipIconX+chipIcon))
	}
	fits := wide+beside <= room
	if !fits && narrow+beside <= room {
		dates, fits = stacked, true
	} else if wide+1 > room {
		dates = stacked
	}
	line := func() {
		ui.Text(c, dates).FontSize(11.5).TextColor(pal.textFaint).Tooltip(strings.Join(full, "\n")).Shrink(0)
	}
	if fits {
		ui.Row(c.Key("dates")).Gap(chipGap).AlignItems(ui.Center).Children(func() {
			line()
			ui.Spacer(c)
			pullChips(c, chips)
		})
		return
	}
	ui.Row(c.Key("dates")).Children(line)
	if len(chips) > 0 {
		ui.Row(c.Key("chips")).GapX(chipGap).GapY(4).AlignItems(ui.Center).Justify(ui.End).Wrap().Children(func() { pullChips(c, chips) })
	}
}

func pullChips(c *ui.Context, chips []prChip) {
	for i, ch := range chips {
		b := ui.Row(c.Key(i)).Height(17).Padding(0, chipPad).Gap(chipIconX).Radius(5).AlignItems(ui.Center).Shrink(0).
			Background(ch.col.Alpha(0.13)).TextColor(ch.col).Tooltip(ch.tip)
		if ch.own {
			b.InsetShadow(0, 0, 0, 1, ch.col.Alpha(0.55))
		}
		b.Children(func() {
			ui.Text(c, ch.text).FontSize(11).FontWeight(ch.weight()).SingleLine()
			for _, ic := range ch.icons {
				ui.Icon(c, ic).Size(chipIcon, chipIcon).Shrink(0)
			}
		})
	}
}

// agentLine is an agent at a pull request's review, under its row: its
// status, its name, what it says, else where it works, and since when. A
// click goes to its session. Of a review whose session closed, it is the
// worktree left, whose menu a click opens.
func (a *App) agentLine(c *ui.Context, pal *palette, s *proto.Session, pane *proto.Pane, it pullsItem, ra reviewAgent) {
	menu := func(m *ui.Menu) { a.reviewAgentMenu(m, s, pane, it, ra) }
	key := ra.path
	if ra.session != nil {
		key = ra.session.ID
	}
	// Its hover shows past the text on either side, which stays in line
	// with the row's.
	line := ui.Row(c.Key("agent-"+key)).Height(22).Margin(0, -4).Padding(0, 4).Gap(6).Radius(6).AlignItems(ui.Center).Cursor(ui.CursorPointer)
	if line.Hovered() {
		line.Background(pal.rowHover)
	}
	text := func(s string, col ui.Color) {
		ui.Text(c, s).FontSize(11.5).TextColor(col).SingleLine().Ellipsis("…").MinWidth(0).Grow(1)
	}
	if ra.session == nil {
		detail := locales.PrsAgentClosed(ra.branch)
		if ra.files > 0 {
			detail += " · " + locales.PrsAgentChanged(ra.files)
		}
		line.Label(locales.PrsAgentOptions()).Tooltip(detail).Menu(menu).ContextMenu(menu)
		line.Children(func() {
			ui.Icon(c, folderIcon).Size(13, 13).TextColor(pal.textFaint).Shrink(0)
			text(detail, pal.textFaint)
			ui.Icon(c, moreIcon).Size(13, 13).TextColor(pal.textMuted).Shrink(0)
		})
		return
	}
	p := a.reviewPane(ra.session, it.review.draft)
	name, detail, col := p.Agent, strings.Join(strings.Fields(p.Message), " "), pal.textMuted
	if name == "" {
		name = locales.PrsAgent()
	}
	switch {
	case detail != "":
	case ra.branch != "":
		detail, col = ra.branch, pal.textFaint
	default:
		detail, col = a.hostOf(ra.session.ID).shortDir(p.WorkDir()), pal.textFaint
	}
	status := p.Status
	switch {
	case preparing(p):
		status = proto.Working
	case p.Launch != nil && p.Launch.Phase == proto.SetupFailed:
		detail, col = strings.Join(strings.Fields(p.Launch.Error), " "), pal.danger
	case p.Status == proto.Waiting:
		col = pal.attention
	}
	line.Tooltip(detail).ContextMenu(menu)
	if line.Clicked() {
		a.selectSession(ra.session.ID)
	}
	line.Children(func() {
		statusIconP(c, pal, status, p.Unread, p.Progress, 13)
		ui.Text(c, name).FontSize(11.5).FontWeight(600).TextColor(pal.textMuted).SingleLine().Shrink(0)
		text(detail, col)
		if !line.Hovered() {
			ui.Text(c, ago(p.Since, c.Now())).FontSize(11.5).TextColor(pal.textFaint).FontFeatures("tnum").SingleLine().Shrink(0)
			return
		}
		b := ui.ButtonBase(c.Key("menu")).Size(20, 20).Radius(5).Center().TextColor(pal.textMuted).Shrink(0).
			Label(locales.PrsAgentOptions()).Tooltip(locales.PrsAgentOptions())
		if b.Hovered() {
			b.Background(pal.rowHover)
		}
		b.Children(func() { ui.Icon(c, moreIcon).Size(13, 13) })
		b.Menu(menu)
	})
}

// reviewPane is the pane of a session that reviews: its draft's agent's,
// else the first that runs an agent, else its lead.
func (a *App) reviewPane(s *proto.Session, dr proto.PRReviewDraft) *proto.Pane {
	if ds := a.draftSession(dr); ds != nil && ds.ID == s.ID {
		if p := a.draftAgent(dr); p != nil {
			return p
		}
	}
	if i := slices.IndexFunc(s.Panes, func(p proto.Pane) bool { return p.Agent != "" }); i >= 0 {
		return &s.Panes[i]
	}
	return &s.Pane
}

// commentsLine is a pull request's draft review, under its row: how it
// stands and how many comments it has, which a click opens.
func (a *App) commentsLine(c *ui.Context, pal *palette, pane *proto.Pane, it pullsItem) {
	label, fg := locales.PrsReviewReady(), pal.onAccent
	b := ui.ButtonBase(c.Key("comments")).Height(24).Padding(0, 7, 0, 8).Gap(6).Radius(6).AlignItems(ui.Center).Justify(ui.Start).Margin(1, 0, 0, 0)
	lit := b2f(b.Hovered() || b.Pressed())
	switch it.review.mark {
	case draftReviewing:
		label, fg = locales.PrsReviewing(), pal.accent
		b.Background(pal.accent.Alpha(0.12 + 0.06*lit))
	case draftOwn:
		label, fg = locales.PrsYourDraft(), pal.accent
		b.Background(pal.accent.Alpha(0.08*lit)).InsetShadow(0, 0, 0, 1, pal.accent.Alpha(0.45))
	default:
		b.Background(accentFace(pal, b.Hovered(), b.Pressed()))
	}
	n := len(it.review.draft.Comments)
	say := label
	if n > 0 {
		say += " · " + locales.PrsDraftComments(n)
	}
	b.TextColor(fg).Label(say).Tooltip(say)
	b.Children(func() {
		if it.review.mark == draftReady {
			ui.Text(c, "✓").FontSize(11.5).FontWeight(700).SingleLine().Shrink(0)
		}
		ui.Text(c, label).FontSize(11.5).FontWeight(650).SingleLine().Ellipsis("…").MinWidth(0).Grow(1)
		if n > 0 {
			ui.Icon(c, commentIcon).Size(12, 12).Shrink(0)
			ui.Text(c, strconv.Itoa(n)).FontSize(11.5).FontWeight(600).FontFeatures("tnum").SingleLine().Shrink(0)
		}
		ui.Icon(c, chevronIcon).Size(9, 9).Shrink(0)
	})
	if b.Clicked() {
		a.openReview(pane, it)
	}
}
