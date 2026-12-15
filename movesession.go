package main

import (
	"cmp"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"kero/internal/proto"

	"kero/locales"
)

// Moving a session, with its agent's conversation, to another checkout of
// its repository, as kero worktree handoff does: a new worktree, one that
// is there already, or the main checkout; and the question of what
// becomes of the session's own worktree, once it moved off it.

// moveMenu is the worktrees of the repository of pane, the agent's pane
// of the session whose menu is open, as of at.
type moveMenu struct {
	pane    string
	at      time.Time
	loading bool
	loaded  bool
	wts     []proto.GitWorktree
}

// moveFresh is how long the menu's worktrees stay as they were read.
const moveFresh = 3 * time.Second

// moveToWorktreeMenu is a session's Move to Worktree: of its agent's
// pane, the first that runs one, as the session's lead is.
func (a *App) moveToWorktreeMenu(m *ui.Menu, s *proto.Session) {
	pane := s.PaneByID(s.Lead)
	if pane == nil || pane.Agent == "" {
		pane = nil
		for i := range s.Panes {
			if s.Panes[i].Agent != "" {
				pane = &s.Panes[i]
				break
			}
		}
	}
	if pane == nil {
		m.Item(locales.SessionMoveToWorktree()).Disabled(true)
		return
	}
	id, pid, root := s.ID, pane.ID, ""
	if pane.Git != nil {
		root = pane.Git.Root
	}
	m.Submenu(locales.SessionMoveToWorktree(), func(m *ui.Menu) {
		if root == "" {
			m.Item(locales.MoveNoRepository()).Disabled(true)
			return
		}
		if m.Item(locales.MoveNewWorktree()).Chosen() {
			a.defer_(func() { a.askMoveToNew(id, pid) })
		}
		m.Separator()
		wts, ok := a.moveTargets(pid)
		if !ok {
			m.Item(locales.MoveLoading()).Disabled(true)
			return
		}
		var main *proto.GitWorktree
		for i := range wts {
			w := &wts[i]
			switch {
			case w.Main:
				main = w
			case !w.Prunable:
				here := sameCheckout(w.Path, root)
				if m.Item(cmp.Or(w.Branch, proto.DirName(w.Path))).Checked(here).Disabled(here).Chosen() {
					path := w.Path
					a.defer_(func() { a.moveSessionTo(id, proto.HandoffParams{Pane: pid, Branch: path}) })
				}
			}
		}
		if main != nil {
			if len(wts) > 1 {
				m.Separator()
			}
			here := sameCheckout(main.Path, root)
			if m.Item(locales.MoveMainCheckout(cmp.Or(main.Branch, proto.DirName(main.Path)))).Checked(here).Disabled(here).Chosen() {
				a.defer_(func() { a.moveSessionTo(id, proto.HandoffParams{Pane: pid, Main: true}) })
			}
		}
	})
}

// moveFirst is how long a menu waits for the worktrees of a pane it has
// none of yet: a menu the system draws is built once, as it opens, and
// would list none of what came after.
const moveFirst = 300 * time.Millisecond

// sameCheckout tells whether a and b spell one folder of a host, which
// may be another machine than the app's: by their names alone, of any
// case and either slash.
func sameCheckout(a, b string) bool {
	spell := func(p string) string {
		return strings.TrimRight(strings.ReplaceAll(p, `\`, "/"), "/")
	}
	return strings.EqualFold(spell(a), spell(b))
}

// moveTargets is the worktrees of pane's repository for the menu, read
// anew when they are of another pane or old; ok once they were read. The
// first of a pane it waits for, a moment (moveFirst).
func (a *App) moveTargets(pane string) ([]proto.GitWorktree, bool) {
	mv := &a.move
	first := mv.pane != pane
	if first {
		*mv = moveMenu{pane: pane}
	}
	if cl := a.hostOf(pane).cl; cl != nil && !mv.loading && time.Since(mv.at) > moveFresh {
		mv.loading = true
		type read struct {
			res proto.GitWorktrees
			err error
		}
		got := make(chan read, 1)
		take := func(r read) {
			if mv := &a.move; mv.pane == pane && mv.loading {
				mv.loading, mv.at = false, time.Now()
				if r.err == nil {
					mv.wts, mv.loaded = r.res.Worktrees, true
				}
			}
		}
		go func() {
			var r read
			r.err = cl.Call("git.worktrees", proto.GitWorktreesParams{Pane: pane}, &r.res)
			got <- r
			// For a menu that didn't wait, or waited too short.
			a.update(func() {
				select {
				case r := <-got:
					take(r)
				default:
				}
			})
		}()
		if first {
			select {
			case r := <-got:
				take(r)
			case <-time.After(moveFirst):
			}
		}
	}
	return mv.wts, mv.loaded
}

// askMoveToNew asks the branch of the new worktree that session id moves
// into, with the agent of pane.
func (a *App) askMoveToNew(id, pane string) {
	s := a.session(id)
	if s == nil {
		return
	}
	a.askName(locales.MoveNewTitle(s.DisplayName(a.set.SessionName)), locales.MoveNewDetail(), locales.GitBranchName(), "", locales.MoveAction(), func(name string) {
		a.moveSessionTo(id, proto.HandoffParams{Pane: pane, Branch: name})
	})
}

// moveSessionTo has kerod move session id as p says, once its agent's
// turn ends, and tells where to.
func (a *App) moveSessionTo(id string, p proto.HandoffParams) {
	s, h := a.session(id), a.hostOf(id)
	if s == nil {
		return
	}
	cl := h.cl
	if cl == nil {
		a.toast(locales.HostNotConnected(h.label()))
		return
	}
	name := s.DisplayName(a.set.SessionName)
	go func() {
		var res proto.HandoffResult
		err := cl.Call("worktree.handoff", p, &res)
		a.update(func() {
			if err != nil {
				a.toast(err.Error())
				return
			}
			a.move.at = time.Time{}
			a.toast(locales.MoveStarted(name, h.shortDir(res.Path)))
		})
	}()
}

// askLeftWorktrees asks, of each session that moved off the worktree
// kero made for it (proto.Session.Left), whether that worktree goes: once
// for each, and one question at a time.
func (a *App) askLeftWorktrees() {
	left := map[string]string{}
	for i := range a.st.Sessions {
		if s := &a.st.Sessions[i]; s.Left != nil {
			left[s.ID] = s.Left.Path
		}
	}
	for id, path := range a.leftAsked {
		if left[id] != path {
			delete(a.leftAsked, id)
		}
	}
	if a.confirm != nil && a.confirm.open {
		return
	}
	for id, path := range left {
		if a.leftAsked[id] != path {
			if a.leftAsked == nil {
				a.leftAsked = map[string]string{}
			}
			a.leftAsked[id] = path
			a.askLeftWorktree(id, path)
			return
		}
	}
}

// askLeftWorktree asks whether the worktree at path, which session id
// moved off, goes, as askCloseWorktree asks of a session that closes. A
// worktree a session works in stays, unasked. The answer is for that
// worktree alone: the session may leave another before it is given.
func (a *App) askLeftWorktree(id, path string) {
	s, h := a.session(id), a.hostOf(id)
	cl := h.cl
	if s == nil || cl == nil {
		delete(a.leftAsked, id)
		return
	}
	name := s.DisplayName(a.set.SessionName)
	go func() {
		var wc proto.WorktreeCheck
		err := cl.Call("worktree.left.check", proto.LeftParams{ID: id, Path: path}, &wc)
		a.update(func() {
			if err != nil || a.session(id) == nil {
				return
			}
			keep := func() { a.call(id, "worktree.left", proto.LeftParams{ID: id, Path: path}, func(error) {}) }
			if wc.Shared {
				keep()
				return
			}
			remove := func(force bool) func() {
				return func() {
					a.call(id, "worktree.left", proto.LeftParams{ID: id, Path: path, Remove: true, Force: force}, func(err error) {
						if err != nil {
							a.toast(locales.WorktreeRemoveFailed(err.Error()))
							// It stays, with its question: asked anew, of
							// what it holds by now.
							delete(a.leftAsked, id)
						}
					})
				}
			}
			if a.confirm != nil && a.confirm.open {
				// Another question came first: this one is asked after it.
				delete(a.leftAsked, id)
				return
			}
			a.confirm = worktreeQuestion(locales.WorktreeLeftTitle(name), h.shortDir(wc.Path), wc, keep, remove)
		})
	}()
}
