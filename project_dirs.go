package main

import (
	"strconv"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"kero/internal/proto"

	"kero/locales"
)

// A project's additional directories (proto.Project.Dirs): other
// repositories its sessions work on from its own, whose pull requests the
// Review tab lists under the pane's (pulls.go).

// prPane is the pane a pull request call names along with dir: none for
// a pull request of an additional directory, so that kerod acts on that
// directory's repository alone, and fails when it is gone, rather than
// fall back to the pane's, where pull request #N is another.
func prPane(pane, dir string) string {
	if dir != "" {
		return ""
	}
	return pane
}

// projectDirItems are the project menu's items of its additional
// directories: Add Directory…, and Remove Directory, one item each.
func (a *App) projectDirItems(m *ui.Menu, h *host, p proto.Project) {
	if m.Item(locales.ProjectAddDir()).Disabled(p.ID == "").Chosen() {
		a.addProjectDir(h, p.ID)
	}
	if len(p.Dirs) > 0 {
		m.Submenu(locales.ProjectRemoveDir(), func(m *ui.Menu) {
			for _, dir := range p.Dirs {
				if m.Item(h.shortDir(dir)).Tooltip(dir).Chosen() {
					a.removeProjectDir(h, p.ID, dir)
				}
			}
		})
	}
}

// addProjectDir asks for a folder of the project's host, as Open Project
// does, and adds it to the project: with the system's dialog on this
// machine alone, else with the app's picker, on the host.
func (a *App) addProjectDir(h *host, id string) {
	add := func(dir string) {
		a.callOn(h, "project.addDir", proto.ProjectParams{ID: id, Dir: dir}, nil)
	}
	if h.remote() || len(a.hosts) > 1 {
		a.openProjectOn(h)
		if a.picker.open {
			a.picker.add = add
		}
		return
	}
	win := a.win
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent: win, Title: locales.ProjectAddDirTitle(), Directory: true, ButtonLabel: locales.ProjectAdd(),
			Message: locales.ProjectAddDirMessage(),
		})
		if err != nil || len(paths) == 0 {
			return
		}
		a.update(func() { add(paths[0]) })
	}()
}

// removeProjectDir takes an additional directory out of a project.
func (a *App) removeProjectDir(h *host, id, dir string) {
	a.callOn(h, "project.removeDir", proto.ProjectParams{ID: id, Dir: dir}, nil)
}

// sectionHeader is an additional directory's section's header: its
// repository, as the toolbar's button names the pane's, whose menu picks
// another of its remotes, opens it on GitHub, sets it up, or takes the
// directory out of the project; the count of its pull requests, and a
// spinner while they come.
func (a *App) sectionHeader(c *ui.Context, pal *palette, s *proto.Session, h *host, dir string, l *pullsList) {
	slug := pullsSlug(l.res)
	label := slug
	if label == "" {
		label = h.shortDir(dir)
	}
	ui.Row(c.Key("section")).FillWidth().Margin(10, 0, 2, 0).Padding(0, 4).Gap(6).AlignItems(ui.Center).Children(func() {
		b := ui.ButtonBase(c.Key("repo")).Height(24).Padding(0, 6).Gap(6).Radius(6).AlignItems(ui.Center).MinWidth(0).Shrink(1).
			TextColor(pal.text).Label(label).Tooltip(dir)
		if b.Hovered() || b.Pressed() {
			b.Background(pal.rowHover)
		}
		b.Children(func() {
			ui.Icon(c, prIcon).Size(12, 12).TextColor(pal.textMuted).Shrink(0)
			ui.Text(c, label).FontSize(12.5).FontWeight(600).SingleLine().Ellipsis("…").MinWidth(0)
			ui.Icon(c, chevronDownIcon).Size(9, 9).TextColor(pal.textFaint).Shrink(0)
		})
		b.Menu(func(m *ui.Menu) {
			if l.res != nil {
				if len(l.res.Repos) > 1 {
					for _, r := range l.res.Repos {
						if m.Item(r.Slug + " (" + r.Remote + ")").Checked(r.Remote == l.res.Remote).Chosen() {
							l.remote = r.Remote
						}
					}
					m.Separator()
				}
				for _, r := range l.res.Repos {
					if r.Remote == l.res.Remote && m.Item(locales.PrsOpenRepo()).Chosen() {
						openURL(r.URL + "/pulls")
					}
				}
				if slug != "" && m.Item(locales.PrsSetup()).Chosen() {
					a.openReviewSetup(slug)
				}
				m.Separator()
			}
			if m.Item(locales.PrsRemoveDir()).Chosen() {
				a.removeProjectDir(h, s.Project, dir)
			}
		})
		if l.res != nil && l.res.Error == "" {
			ui.Text(c, strconv.Itoa(len(l.res.PRs))).FontSize(11.5).FontFeatures("tnum").TextColor(pal.textFaint).Shrink(0)
		}
		ui.Spacer(c)
		if l.busy {
			ui.Spinner(c).Size(11, 11).Margin(0, 4, 0, 0)
		}
	})
}
