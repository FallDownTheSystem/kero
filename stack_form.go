package main

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"kero/internal/proto"
	"kero/internal/settings"

	"kero/locales"
)

// Opening the pull requests of a stack's branches at once: one form with a
// title and a description for each, whose button pushes the branches,
// opens the pull requests from the lowest up, and links them.

// stackForm is the pull requests being made, of a stack's branches.
type stackForm struct {
	stackAt
	base    string        // the branch the lowest of rows goes into
	trunk   string        // the stack's
	below   []int         // the open pull requests under them, the lowest first
	rows    []stackPRForm // the lowest first
	loading bool
	making  bool
	err     string
	scroll  ui.ScrollState
}

// stackPRForm is one of them: on, that it is to be made now.
type stackPRForm struct {
	proto.PRStackDraft
	on       bool
	writing  string // the run that writes its text, as prForm's
	writeErr string
}

// openStackForm shows the form of the pull requests st's branches lack.
func (a *App) openStackForm(at stackAt, st *proto.PRStack) {
	below, branches := unopened(st)
	f := &stackForm{stackAt: at, base: st.Base, trunk: st.Base, below: layerNumbers(below), loading: true}
	if len(below) > 0 {
		f.base = below[len(below)-1].Head
	}
	ps := &a.side.pulls
	ps.open, ps.form, ps.page = f, nil, nil
	a.openPRView(at.pane)
	cl := a.hostOf(at.pane).cl
	if cl == nil {
		return
	}
	p := proto.PRStackDraftParams{Pane: prPane(at.pane, at.dir), Dir: at.dir, Remote: at.remote, Base: f.base}
	for _, l := range branches {
		p.Branches = append(p.Branches, l.Head)
	}
	go func() {
		var drafts []proto.PRStackDraft
		err := cl.Call("pr.stack.draft", p, &drafts)
		a.update(func() {
			f.loading = false
			if err != nil {
				f.err = err.Error()
				return
			}
			for _, d := range drafts {
				f.rows = append(f.rows, stackPRForm{PRStackDraft: d, on: true})
			}
			// Nothing goes on top of one with nothing in it.
			for i, d := range drafts {
				if d.Commits == 0 {
					f.tick(i, false)
					break
				}
			}
		})
	}()
}

// tick has row i made, with those below it that it goes into, or left out,
// with those above, which go into it.
func (f *stackForm) tick(i int, on bool) {
	for j := range f.rows {
		if on && j <= i || !on && j >= i {
			f.rows[j].on = on
		}
	}
}

// ticked is how many of the rows are to be made: the lowest ones.
func (f *stackForm) ticked() int {
	n := 0
	for n < len(f.rows) && f.rows[n].on {
		n++
	}
	return n
}

func (a *App) stackFormView(c *ui.Context, pal *palette) {
	ps := &a.side.pulls
	f := ps.open
	ui.Row(c.Key("form-bar")).Shrink(0).Height(32).Padding(0, 12, 4, 6).Gap(4).AlignItems(ui.Center).Children(func() {
		iconButton(c, "back", chevronLeftIcon, locales.PrsBack(), pal, func() { ps.open = nil })
		ui.Text(c, locales.PrsStackFormTitle(f.trunk)).FontSize(13.5).FontWeight(650).TextColor(pal.text).SingleLine().Ellipsis("…").MinWidth(0)
	})
	switch {
	case f.loading:
		ui.Column(c).Grow(1).Center().Children(func() { ui.Spinner(c) })
		return
	case len(f.rows) == 0:
		a.sideMessage(c, pal, locales.PrsCantDraft(), f.err)
		return
	}
	_, removed, _ := a.diffColors(c, pal)
	ui.Scroll(c.Key("stack-form")).Grow(1).MinHeight(0).TrackScroll(&f.scroll).Children(func() {
		ui.Column(c).Padding(0, 12, 16, 12).Gap(10).AlignItems(ui.Stretch).Children(func() {
			ui.Text(c, locales.PrsStackFormDetail()).FontSize(12.5).TextColor(pal.textMuted).LineHeight(1.4)
			if f.err != "" {
				ui.Text(c.Key("err"), f.err).FontSize(12).TextColor(removed).LineHeight(1.35).Selectable()
			}
			for i := len(f.rows) - 1; i >= 0; i-- {
				a.stackPRFields(c, pal, f, i)
			}
			if n := len(f.below); n > 0 {
				ui.Text(c.Key("on"), locales.PrsStackOnTopOf(numbered(f.below))).FontSize(12).TextColor(pal.textFaint).LineHeight(1.35)
			}
		})
	})
	a.stackCreateBar(c, pal, f)
}

// stackPRFields is a pull request of the form: whether it is made, what it
// brings, and its text.
func (a *App) stackPRFields(c *ui.Context, pal *palette, f *stackForm, i int) {
	r := &f.rows[i]
	card := ui.Column(c.Key("pr-"+r.Branch)).Padding(10).Gap(8).Radius(9).AlignItems(ui.Stretch).InsetShadow(0, 0, 0, 1, pal.text.Alpha(0.1))
	card.Children(func() {
		ui.Row(c.Key("head")).Gap(8).AlignItems(ui.Center).Children(func() {
			on := r.on
			ui.Checkbox(c.Key("on"), &on, "").Label(r.Branch).Disabled(f.making || r.Commits == 0)
			if on != r.on {
				f.tick(i, on)
			}
			ui.Text(c, r.Branch+" → "+r.Base).FontSize(12.5).FontWeight(600).TextColor(pal.text).SingleLine().Ellipsis("…").MinWidth(0).Grow(1)
			ui.Text(c, locales.PrsCommits(r.Commits)+" · "+locales.PrsFiles(r.Files)).FontSize(11.5).TextColor(pal.textFaint).SingleLine().Shrink(0)
		})
		if r.Commits == 0 {
			ui.Text(c.Key("none"), locales.PrsStackEmpty()).FontSize(12).TextColor(pal.textFaint).LineHeight(1.35)
			return
		}
		if !r.on {
			return
		}
		frame := ui.Row(c.Key("title")).AlignItems(ui.Center).Cursor(ui.CursorText)
		var in, area ui.Element
		frame.Children(func() {
			in = ui.TextInputBase(c.Key("in"), &r.Title).Grow(1).MinWidth(0).Height(32).Padding(0, 8).FontSize(13.5).FontWeight(600).
				Placeholder(locales.PrsTitle()).Label(locales.PrsTitle())
			a.stackWriteButton(c, pal, f, r)
		})
		fieldLook(c, frame, in.Focused(), pal).Padding(0)
		body := ui.Row(c.Key("body")).AlignItems(ui.Start).Cursor(ui.CursorText)
		body.Children(func() {
			area = ui.TextAreaBase(c.Key("in"), &r.Body).Grow(1).MinWidth(0).MinHeight(64).MaxHeight(220).Padding(8).FontSize(13).
				Placeholder(locales.PrsBodyPlaceholder()).Label(locales.PrsBody())
		})
		fieldLook(c, body, area.Focused(), pal).Padding(0)
		if in.Focused() || area.Focused() {
			a.side.editing = true
		}
		if r.writeErr != "" {
			_, removed, _ := a.diffColors(c, pal)
			ui.Text(c.Key("write-err"), r.writeErr).FontSize(12).TextColor(removed).LineHeight(1.35).Selectable()
		}
	})
}

// stackWriteButton has an agent write a pull request's title and
// description, from its branch's commits alone, or stops it.
func (a *App) stackWriteButton(c *ui.Context, pal *palette, f *stackForm, r *stackPRForm) {
	b, clicked := writeButton(c, pal, r.writing != "")
	b.Disabled(f.making)
	if !clicked {
		return
	}
	cl := a.hostOf(f.pane).cl
	if cl == nil {
		return
	}
	if r.writing != "" {
		go cl.Call("git.cancel", proto.IDParams{ID: r.writing}, nil)
		r.writing = ""
		return
	}
	id, branch := opID(), r.Branch
	r.writing, r.writeErr = id, ""
	p := proto.PRMessageParams{Pane: f.pane, ID: id, Remote: f.remote, Branch: branch, Base: r.Base, Command: a.set.CommitMessageCommand, Prompt: a.set.PRMessagePrompt,
		Repos: a.repoPrompts(func(r settings.ReviewSetup) string { return r.PRPrompt })}
	go func() {
		var res proto.PRMessage
		err := cl.Call("pr.message", p, &res)
		a.update(func() {
			for i := range f.rows {
				r := &f.rows[i]
				if r.writing != id {
					continue // stopped, or made since
				}
				r.writing = ""
				if err == nil {
					r.Title, r.Body = res.Title, res.Body
				} else if err.Error() != "canceled" {
					r.writeErr = locales.GitWriteFailed(err.Error())
				}
			}
		})
	}()
}

// stackCreateBar makes the pull requests ticked, or, by its menu, drafts
// of them.
func (a *App) stackCreateBar(c *ui.Context, pal *palette, f *stackForm) {
	n := f.ticked()
	can, tip := n > 0 && !f.making, locales.PrsStackCreateTip()
	for _, r := range f.rows[:n] {
		if strings.TrimSpace(r.Title) == "" {
			can, tip = false, locales.PrsTitleFirst()
		}
	}
	box := ui.Column(c.Key("create")).Shrink(0).Padding(8, 12, 12, 12).AlignItems(ui.Stretch)
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		p.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W, H: 1}, pal.text.Alpha(0.08), 0)
	})
	box.Children(func() {
		ui.Row(c.Key("buttons")).Gap(1).AlignItems(ui.Stretch).Children(func() {
			label := locales.PrsStackCreateN(n)
			b := ui.ButtonBase(c.Key("create-btn")).Height(28).Grow(1).Padding(0, 12).Gap(6).Center().Label(label).Tooltip(tip)
			commitFace(b, pal, can, can, 8, 2)
			b.Children(func() {
				if f.making {
					ui.Spinner(c).Size(12, 12)
				} else {
					ui.Icon(c, prIcon).Size(13, 13)
				}
				ui.Text(c, label).FontSize(13).FontWeight(550).SingleLine().Ellipsis("…").MinWidth(0)
			})
			if b.Clicked() && can {
				a.openStackPRs(f, false)
			}
			opts := ui.ButtonBase(c.Key("create-opts")).Width(28).Height(28).Radius(8).Center().Label(locales.PrsCreateOptions()).Tooltip(locales.PrsCreateOptions())
			commitFace(opts, pal, can, can, 2, 8)
			opts.Children(func() { ui.Icon(c, chevronDownIcon).Size(10, 10) })
			opts.Menu(func(m *ui.Menu) {
				if m.Item(locales.PrsStackCreateDrafts()).Disabled(!can).Chosen() {
					a.openStackPRs(f, true)
				}
			})
		})
	})
}

// openStackPRs has kerod push the ticked branches and make their pull
// requests. Those it made leave the form when one fails, which keeps the
// rest to try again.
func (a *App) openStackPRs(f *stackForm, draft bool) {
	h := a.hostOf(f.pane)
	cl := h.cl
	if cl == nil {
		return
	}
	n := f.ticked()
	p := proto.PRStackOpenParams{Pane: prPane(f.pane, f.dir), Dir: f.dir, Remote: f.remote, Base: f.base, Below: f.below, Draft: draft}
	for _, r := range f.rows[:n] {
		p.PRs = append(p.PRs, r.PRStackDraft)
	}
	f.making, f.err = true, ""
	go func() {
		var res proto.PRStackOpened
		err := cl.Call("pr.stack.open", p, &res)
		a.update(func() {
			f.making = false
			a.side.pulls.stale(h, f.dir)
			if err != nil {
				f.err = locales.PrsCreateFailed(err.Error())
				return
			}
			if made := len(res.Numbers); made < n {
				if made > 0 {
					f.base = f.rows[made-1].Branch
				}
				f.below, f.rows = append(f.below, res.Numbers...), f.rows[made:]
				f.err = locales.PrsCreateFailed(res.Error)
				if made > 0 {
					f.err = locales.PrsStackSome(numbered(res.Numbers), res.Error)
				}
				return
			}
			if res.Error != "" {
				a.toast(locales.PrsStackNotLinked(res.Error))
			} else {
				a.toast(locales.PrsStackOpened(numbered(res.Numbers)))
			}
			if a.side.pulls.open == f {
				a.side.pulls.open = nil
			}
		})
	}()
}
