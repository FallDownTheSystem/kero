package main

import (
	"time"

	"github.com/egoist/mygo/ui"

	"kero/internal/proto"
	"kero/locales"
)

func (g group) inactive(now time.Time) bool {
	return g.project.IsInactive(len(g.sessions), now)
}

func (g group) canChangeSection() bool {
	return g.project.CanChangeSection(len(g.sessions))
}

func (a *App) emptyGroup(id string) (group, bool) {
	if id == "" {
		return group{}, false
	}
	p := a.project(id)
	if p == nil {
		return group{}, false
	}
	for _, s := range a.st.Sessions {
		if s.Project == id {
			return group{}, false
		}
	}
	g := group{project: *p, host: a.hostOf(id)}
	return g, true
}

func (a *App) setProjectInactive(id string, inactive bool) {
	a.call(id, "project.setInactive", proto.ProjectInactiveParams{ID: id, Inactive: inactive}, nil)
}

// dropSection changes only the project's section, never its host or saved position.
func (a *App) dropSection(el ui.Element, inactive bool, now time.Time) bool {
	accepts := func(d projectDrag) bool {
		g, empty := a.emptyGroup(d.id)
		return empty && g.canChangeSection() && g.host == d.host && g.inactive(now) != inactive
	}
	if d, ok := ui.Drop[projectDrag](el); ok && accepts(d) {
		a.defer_(func() { a.setProjectInactive(d.id, inactive) })
	}
	d, over := ui.DragOver[projectDrag](el)
	return over && accepts(d)
}

func (a *App) inactiveSection(c *ui.Context, pal *palette, list []group, gi, at int, n *int) {
	now := c.Now()
	dragged, empty := a.emptyGroup(a.projMove.id)
	movable := empty && dragged.canChangeSection()
	if len(list) == 0 && !movable {
		return
	}
	if movable && dragged.inactive(now) {
		// Also works when this host has no active project to drop on.
		target := ui.Row(c.Key("drop-active-projects")).Height(28).Padding(0, rowInset).AlignItems(ui.Center).Radius(6)
		if a.dropSection(target, false, now) {
			target.Background(pal.rowSelected)
		}
		target.Children(func() { ui.Text(c, locales.SidebarActiveProjects()).FontSize(12.5).TextColor(pal.textMuted) })
	}
	open := a.prefs.InactiveOpen
	hdr := ui.ButtonBase(c.Key("section-inactive")).Height(28).Margin(18, 0, 3, 0).Padding(0, rowInset).Row().Gap(6).Justify(ui.Start).AlignItems(ui.Center).Radius(6).Label(locales.SidebarInactive()).Expanded(open)
	if hdr.Clicked() {
		a.prefs.InactiveOpen = !open
		a.savePrefs()
	}
	if a.dropSection(hdr, true, now) || hdr.Hovered() {
		hdr.Background(pal.rowHover)
	}
	hdr.Children(func() {
		ui.Text(c, locales.SidebarInactive()).FontSize(12.5).FontWeight(600).TextColor(pal.textMuted).SingleLine()
		ui.Textf(c, "%d", len(list)).FontSize(12.5).TextColor(pal.textFaint).FontFeatures("tnum")
		chev := ui.Icon(c, chevronIcon).Size(11, 11).TextColor(pal.textFaint)
		chev.Rotate(chev.AnimateTo("turn", 90*b2f(open), chevronTurn))
	})
	if open {
		ui.Column(c.Key("inactive-projects")).Shrink(0).Padding(0, 0, 0, rowInset).Children(func() {
			for i, g := range list {
				a.groupView(c, pal, g, gi+i+1, at, n)
			}
		})
	}
}
