package main

import (
	"cmp"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"kero/internal/git"
	"kero/internal/proto"

	"kero/locales"
)

// Uncommitted's sections, staged and not, and their files' buttons, which
// stage, unstage and discard them; their changes' own, and those of the
// lines selected of a change, are in the change's bar (diffOptions).

// sectionColor is the color a section's title and the stripe along its
// files are in: the added lines' for what's staged, the modified ones'
// for what isn't.
func (a *App) sectionColor(c *ui.Context, pal *palette, section string) ui.Color {
	added, _, modified := a.diffColors(c, pal)
	switch section {
	case baseStaged:
		return added
	case baseStash:
		return pal.accent
	}
	return modified
}

// indexTitle is a section's title, with the buttons for all of its
// files, list; apart from the section above it, unless the first.
func (a *App) indexTitle(c *ui.Context, pal *palette, pane *proto.Pane, section string, list []proto.GitFile, apart bool) {
	title, icon := locales.GitChanges(), diffIcon
	switch section {
	case baseStaged:
		title, icon = locales.GitStagedChanges(), checkIcon
	case baseStash:
		title, icon = locales.GitToStash(), archiveIcon
	}
	col := a.sectionColor(c, pal, section)
	top := float32(4)
	if apart {
		top = 14 // apart from the files above it, of another section
	}
	band := ui.Row(c.Key("title")).Height(28).Margin(top, 0, 4, 0).Padding(0, 4, 0, 10).Radius(6).Gap(7).AlignItems(ui.Center).Background(col.Alpha(0.1))
	band.Draw(func(p *ui.Painter, r ui.Rect) { p.Fill(ui.Rect{X: r.X, Y: r.Y, W: 3, H: r.H}, col, 0) })
	band.Children(func() {
		ui.Icon(c, icon).Size(13, 13).TextColor(col).Shrink(0)
		ui.Text(c, title).FontSize(12.5).FontWeight(650).TextColor(pal.text).SingleLine().Shrink(0)
		ui.Box(c).Height(16).Padding(0, 6).Radius(8).Center().Background(col.Alpha(0.16)).Children(func() {
			ui.Text(c, itoa(len(list))).FontSize(11).FontFeatures("tnum").TextColor(pal.textMuted).SingleLine()
		})
		ui.Spacer(c)
		a.indexListTools(c, pal, pane, section, list, "")
	})
}

// indexListTools are the buttons of a section's files: all of them, in
// its title's, or those in folder dir of the tree, in its row's.
func (a *App) indexListTools(c *ui.Context, pal *palette, pane *proto.Pane, section string, list []proto.GitFile, dir string) {
	id, root := pane.ID, pane.Git.Root
	if dir != "" {
		var in []proto.GitFile
		for _, f := range list {
			if strings.HasPrefix(f.Path, dir+"/") {
				in = append(in, f)
			}
		}
		list = in
	}
	if len(list) == 0 {
		return
	}
	// A folder's name its files' paths, a renamed file's old one too, as
	// its own button does; the title's none, which is all of them.
	paths := func(files []proto.GitFile) []string {
		if dir == "" {
			return nil
		}
		var out []string
		for _, f := range files {
			out = append(out, f.Path)
			if f.OldPath != "" {
				out = append(out, f.OldPath)
			}
		}
		return out
	}
	unstage, discard, stage := locales.GitUnstageAll(), locales.GitDiscardAll(), locales.GitStageAll()
	if dir != "" {
		unstage, discard, stage = locales.GitUnstage(), locales.GitDiscard(), locales.GitStage()
	}
	scope := changesScope(pane, git.BaseHead)
	if section == baseStash {
		iconButton(c, "unstash-all", closeIcon, locales.GitRemoveFromStash(), pal, func() { a.pickStash(scope, list, false) })
		return
	}
	iconButton(c, "stash-all", archiveIcon, locales.GitAddToStash(), pal, func() { a.pickStash(scope, list, true) })
	if section == baseStaged {
		iconButton(c, "unstage-all", minusIcon, unstage, pal, func() {
			a.moveFiles(pane, section, list, proto.GitOpParams{Op: "unstage", Paths: paths(list)}, locales.GitUnstage())
		})
		return
	}
	iconButton(c, "discard-all", revertIcon, discard, pal, func() {
		title, action := locales.GitDiscardAllTitle(), locales.GitDiscardAll()
		if dir != "" {
			title, action = locales.GitDiscardTitle(dir+"/"), locales.GitDiscardChanges()
		}
		a.discard(id, root, list, title, locales.GitDiscardAllDetail(len(list)), action)
	})
	iconButton(c, "stage-all", plusIcon, stage, pal, func() {
		// Staging a conflict marks it resolved, its markers and all: with
		// conflicts, all stages the other files shown, each marked
		// resolved by its own button.
		files := list
		if slices.ContainsFunc(list, func(f proto.GitFile) bool { return f.Status == "conflict" }) {
			files = slices.DeleteFunc(slices.Clone(list), func(f proto.GitFile) bool { return f.Status == "conflict" })
			if len(files) == 0 {
				return
			}
		}
		p := proto.GitOpParams{Op: "stage", Paths: paths(files)}
		if dir == "" && len(files) < len(list) {
			for _, f := range files {
				p.Paths = append(p.Paths, f.Path)
			}
		}
		a.moveFiles(pane, section, files, p, locales.GitStage())
	})
}

// moveFiles stages or unstages files of section from, p doing it, and
// shows them moved at once, as git and the index fetched after it take a
// moment, the more so on Windows: until an index fetched after p ended
// has them. Each keeps its diff folded or not, as it was, rather than as
// a file first shown is.
func (a *App) moveFiles(pane *proto.Pane, from string, files []proto.GitFile, p proto.GitOpParams, label string) {
	ch := &a.side.changes
	scope := changesScope(pane, git.BaseHead)
	to := baseStaged
	if from == baseStaged {
		to = baseUnstaged
	}
	if ch.collapsed == nil {
		ch.collapsed = map[string]bool{}
	}
	for _, f := range files {
		ch.collapsed[fileKey(scope, to, f.Path)] = a.fileCollapsed(fileKey(scope, from, f.Path), f)
	}
	m := &indexMove{scope: scope, to: to, files: files, started: time.Now()}
	drop := func() { ch.moves = slices.DeleteFunc(ch.moves, func(x *indexMove) bool { return x == m }) }
	if a.runGitFor(pane.ID, pane.Git.Root, p, label, func(string) { m.done = time.Now() }, func(string) bool { drop(); return false }) {
		ch.moves = append(ch.moves, m)
	}
}

// indexMove is files moved to section to, staged or unstaged, by an
// operation that ended at done, zero while it runs.
type indexMove struct {
	scope, to     string
	files         []proto.GitFile
	started, done time.Time
}

// movedIndex is ix with the moves of scope made: each file out of the
// section it left and into the other, as git lists it there, unless it
// is there already.
func movedIndex(ix *proto.GitIndex, moves []*indexMove, scope string) *proto.GitIndex {
	if ix == nil {
		return nil
	}
	out := ix
	for _, m := range moves {
		if m.scope != scope {
			continue
		}
		if out == ix {
			cp := *ix
			cp.Staged, cp.Unstaged = slices.Clone(ix.Staged), slices.Clone(ix.Unstaged)
			out = &cp
		}
		from, to := &out.Unstaged, &out.Staged
		if m.to == baseUnstaged {
			from, to = &out.Staged, &out.Unstaged
		}
		for _, f := range m.files {
			*from = slices.DeleteFunc(*from, func(g proto.GitFile) bool { return g.Path == f.Path })
			if slices.ContainsFunc(*to, func(g proto.GitFile) bool { return g.Path == f.Path }) {
				continue
			}
			switch {
			case m.to == baseStaged && f.Status == "untracked":
				f.Status = "added"
			case m.to == baseStaged && f.Status == "conflict":
				f.Status = "modified"
			case m.to == baseUnstaged && f.Status == "added":
				f.Status = "untracked"
			}
			*to = append(*to, f)
		}
		// As git lists them: by path, untracked files after the others.
		slices.SortStableFunc(*to, func(a, b proto.GitFile) int {
			if ua, ub := a.Status == "untracked", b.Status == "untracked"; ua != ub {
				if ua {
					return 1
				}
				return -1
			}
			return strings.Compare(a.Path, b.Path)
		})
	}
	return out
}

// indexTools are a file's buttons in its section's list: a conflict's,
// the menu that resolves it by a side's version or an agent, and Mark
// Resolved, once it is by hand.
func (a *App) indexTools(c *ui.Context, pal *palette, pane *proto.Pane, ix *proto.GitIndex, section string, f proto.GitFile) {
	id, root := pane.ID, pane.Git.Root
	paths := []string{f.Path}
	if f.OldPath != "" {
		paths = append(paths, f.OldPath)
	}
	name := path.Base(f.Path)
	scope := changesScope(pane, git.BaseHead)
	switch {
	case section == baseStash:
		iconButton(c, "unstash", closeIcon, locales.GitRemoveFromStash(), pal, func() { a.pickStash(scope, []proto.GitFile{f}, false) })
		return
	case f.Status != "conflict":
		// Git stashes no file in conflict.
		iconButton(c, "to-stash", archiveIcon, locales.GitAddToStash(), pal, func() { a.pickStash(scope, []proto.GitFile{f}, true) })
	}
	switch {
	case section == baseStaged:
		iconButton(c, "unstage", minusIcon, locales.GitUnstage(), pal, func() {
			a.moveFiles(pane, section, []proto.GitFile{f}, proto.GitOpParams{Op: "unstage", Paths: paths}, locales.GitUnstage())
		})
	case f.Status == "conflict":
		ours, theirs := sideNames(ix)
		b := ui.ButtonBase(c.Key("resolve")).Size(28, 26).Radius(6).Center().TextColor(pal.textMuted).Label(locales.GitResolve()).Tooltip(locales.GitResolve())
		if b.Hovered() || b.Pressed() {
			b.Background(pal.rowHover).TextColor(pal.text)
		}
		b.Children(func() { ui.Icon(c, mergeIcon).Size(15, 15) })
		b.Menu(func(m *ui.Menu) {
			if m.Item(locales.GitOpenMergeEditor()).Chosen() {
				a.openMerge(pane, f)
			}
			m.Separator()
			if m.Item(locales.GitUseSide(menuName(ours))).Chosen() {
				a.resolveSide(pane, f, git.SideOurs, ours)
			}
			if m.Item(locales.GitUseSide(menuName(theirs))).Chosen() {
				a.resolveSide(pane, f, git.SideTheirs, theirs)
			}
			m.Separator()
			if m.Item(locales.GitResolveWithAgent()).Disabled(a.agentPane(pane) == nil).Chosen() {
				a.resolveWithAgent(pane, ix, []string{f.Path})
			}
		})
		iconButton(c, "resolved", checkIcon, locales.GitMarkResolved(), pal, func() {
			a.moveFiles(pane, section, []proto.GitFile{f}, proto.GitOpParams{Op: "stage", Paths: paths}, locales.GitStage())
		})
	default:
		title, detail, action := locales.GitDiscardTitle(name), locales.GitDiscardDetail(), locales.GitDiscardChanges()
		switch f.Status {
		case "untracked":
			title, detail, action = locales.GitDeleteTitle(name), locales.GitDeleteDetail(), locales.GitDeleteFile()
		case "deleted":
			title, detail, action = locales.GitRestoreTitle(name), locales.GitRestoreDetail(), locales.GitRestoreFile()
		}
		iconButton(c, "discard", revertIcon, locales.GitDiscard(), pal, func() {
			a.discard(id, root, []proto.GitFile{f}, title, detail, action)
		})
		iconButton(c, "stage", plusIcon, locales.GitStage(), pal, func() {
			a.moveFiles(pane, section, []proto.GitFile{f}, proto.GitOpParams{Op: "stage", Paths: paths}, locales.GitStage())
		})
	}
}

// pickStash adds files of Uncommitted to those to stash, or takes them
// out, as their buttons in the tree do; a file in conflict, which git
// stashes not, stays.
func (a *App) pickStash(scope string, files []proto.GitFile, add bool) {
	ch := &a.side.changes
	if ch.toStash == nil {
		ch.toStash = map[string]map[string]bool{}
	}
	set := ch.toStash[scope]
	if set == nil {
		set = map[string]bool{}
		ch.toStash[scope] = set
	}
	for _, f := range files {
		switch {
		case !add:
			delete(set, f.Path)
		case f.Status != "conflict":
			set[f.Path] = true
		}
	}
}

// treeSections are the sections of the Changes tab's tree: the frame's,
// with the files chosen to stash out of theirs and in a section of their
// own, under the others. A file staged and not shows in it once; one
// that is no longer changed drops out of it.
func (a *App) treeSections(cf *changesFrame) []changeSection {
	secs := cf.sections()
	set := a.side.changes.toStash[cf.scope]
	if cf.ix == nil || len(set) == 0 {
		return secs
	}
	var picked []proto.GitFile
	seen := map[string]bool{}
	out := make([]changeSection, 0, len(secs)+1)
	for _, sec := range secs {
		var rest []proto.GitFile
		for _, f := range sec.files {
			if !set[f.Path] {
				rest = append(rest, f)
				continue
			}
			if !seen[f.Path] {
				seen[f.Path] = true
				picked = append(picked, f)
			}
		}
		if len(rest) > 0 {
			out = append(out, changeSection{sec.name, rest})
		}
	}
	if !cf.held {
		for p := range set {
			if !seen[p] {
				delete(set, p)
			}
		}
	}
	if len(picked) == 0 {
		return out
	}
	slices.SortFunc(picked, func(a, b proto.GitFile) int { return strings.Compare(a.Path, b.Path) })
	return append(out, changeSection{baseStash, picked})
}

// stashBar is what stashes the files chosen to stash, under them: the
// stash's name, which may be left out, and its button, which stashes
// their changes, staged and not, untracked files too, leaving the others'
// as they are.
func (a *App) stashBar(c *ui.Context, pal *palette, pane *proto.Pane, scope string, files []proto.GitFile) {
	ch := &a.side.changes
	if ch.stashName == nil {
		ch.stashName = map[string]string{}
	}
	name := ch.stashName[scope]
	stash := false
	ui.Row(c.Key("stash-bar")).Gap(6).AlignItems(ui.Center).Padding(6, 0, 4, 10).Children(func() {
		in := textField(c, "stash-name", &name, locales.GitStashName(), 0, pal)
		stash = in.Submitted()
		stash = fieldButton(c, "stash", locales.GitStashFiles(len(files)), true, pal) || stash
	})
	ch.stashName[scope] = name
	if !stash || len(files) == 0 {
		return
	}
	p := proto.GitOpParams{Op: "stash", Message: strings.TrimSpace(name)}
	for _, f := range files {
		p.Paths = append(p.Paths, f.Path)
		if f.OldPath != "" {
			p.Paths = append(p.Paths, f.OldPath)
		}
		p.IncludeUntracked = p.IncludeUntracked || f.Status == "untracked"
	}
	id, root := pane.ID, pane.Git.Root
	a.guarded(id, root, locales.GitStash(), func() {
		a.runGit(id, root, p, locales.GitStash(), func(string) {
			delete(ch.toStash, scope)
			delete(ch.stashName, scope)
		})
	})
}

// ignore adds a file, or a folder by its path ending in a slash, to its
// worktree's .gitignore: at once while git tracks nothing of it, else as
// the user says, who may take what it tracks out of the repository too,
// as git goes on tracking what .gitignore lists.
func (a *App) ignore(pane *proto.Pane, p string) {
	id, root := pane.ID, pane.Git.Root
	plain := strings.TrimSuffix(p, "/")
	run := func(untrack bool) {
		a.runGit(id, root, proto.GitOpParams{Op: "ignore", Paths: []string{p}, Untrack: untrack}, locales.GitIgnore(), nil)
	}
	a.runGit(id, root, proto.GitOpParams{Op: "tracked", Paths: []string{plain}}, locales.GitIgnore(), func(out string) {
		if out == "" {
			run(false)
			return
		}
		a.confirm = &confirmation{open: true, title: locales.GitIgnoreTrackedTitle(path.Base(plain)), detail: locales.GitIgnoreTrackedDetail(strings.Count(out, "\n") + 1),
			action: locales.GitIgnoreUntrack(), run: func() { run(true) },
			alt: locales.GitIgnoreOnly(), altRun: func() { run(false) }}
	})
}

// discard drops the changes of files not staged once the user says so,
// and as the agents in the worktree allow: tracked files go back to the
// index's, untracked ones go. action is the confirming button's label,
// which says what happens to the files.
func (a *App) discard(pane, root string, files []proto.GitFile, title, detail, action string) {
	var p proto.GitOpParams
	p.Op = "discard"
	for _, f := range files {
		switch f.Status {
		case "conflict":
		case "untracked":
			p.Untracked = append(p.Untracked, f.Path)
		default:
			p.Paths = append(p.Paths, f.Path)
		}
	}
	if len(p.Paths) == 0 && len(p.Untracked) == 0 {
		return
	}
	a.confirm = &confirmation{open: true, title: title, detail: detail, action: action, destroy: true, run: func() {
		a.guarded(pane, root, locales.GitDiscard(), func() { a.runGit(pane, root, p, locales.GitDiscard(), nil) })
	}}
}

// lineActions are, in the bar of a change of a file's diff, the actions
// of the lines selected by their numbers, while some of them are of that
// change: Stage or Unstage, Discard, and Clear, in place of the change's
// own, so that there is one place to stage from. False while none are.
func (a *App) lineActions(c *ui.Context, pal *palette, section string, sf *sideFile, h editor.DiffHunk) bool {
	if sf == nil || sf.d == nil || !sf.d.LineSelection || sf.writing {
		return false
	}
	d := sf.d
	sel := d.SelectedRanges()
	if len(sel) == 0 {
		return false
	}
	hunks := d.Hunks()
	chosen, n := chosenLines(hunks, sel)
	if n == 0 || !touches(chosen, h) {
		return false
	}
	if hunkButton(c, "clear-lines", closeIcon, locales.GitClearLines(), locales.GitClearLines(), pal) {
		d.SetSelectedRanges(nil)
	}
	if section == baseStaged {
		// The index's text, the new side, without the lines.
		if hunkButton(c, "unstage-lines", minusIcon, locales.GitUnstageLines(n), locales.GitUnstageLinesTip(), pal) {
			text := applyLines(d, hunks, not(chosen), d.New.LineEnding())
			d.SetSelectedRanges(nil)
			a.writeIndex(sf, text)
		}
		return true
	}
	if hunkButton(c, "discard-lines", revertIcon, locales.GitDiscardLines(n), locales.GitDiscardLinesTip(), pal) {
		a.discardLines(sf, hunks, chosen)
	}
	// The index's text, the old side, with the lines.
	if hunkButton(c, "stage-lines", plusIcon, locales.GitStageLines(n), locales.GitStageLinesTip(), pal) {
		text := applyLines(d, hunks, withEnding(d.New, chosen), indexEnding(sf))
		d.SetSelectedRanges(nil)
		a.writeIndex(sf, text)
	}
	return true
}

// discardLines puts the old lines of the lines selected back in the file:
// as the user says while an agent works there, so long as the file is
// still the one they chose them in. Its text, refreshed meanwhile, can
// differ in the same lines, as the hunks alone wouldn't tell.
func (a *App) discardLines(sf *sideFile, hunks []editor.DiffHunk, chosen func(editor.DiffSide, int) bool) {
	g := a.paneGit(sf.pane)
	if g == nil {
		return
	}
	d, hash := sf.d, sf.hash
	anyway := len(a.agentsAt(sf.pane, g.Root)) > 0
	a.guardedNow(sf.pane, g.Root, locales.GitDiscard(), func() {
		if sf.d != d || sf.hash != hash || !slices.Equal(d.Hunks(), hunks) {
			a.toast(locales.GitChangeMoved())
			return
		}
		text := applyLines(d, hunks, not(chosen), d.New.LineEnding())
		d.SetSelectedRanges(nil)
		a.writeBack(sf, text, anyway)
	})
}

// indexEnding is the line ending of the text a file's index is to have,
// as a staged change makes it: the index's own, but for a file the index
// hasn't yet, whose text goes as the working tree has it, for git to
// clean as it adds it (SetIndex).
func indexEnding(sf *sideFile) string {
	if sf.f.Status == "untracked" {
		return sf.d.New.LineEnding()
	}
	return sf.d.Old.LineEnding()
}

// touches tells whether a change has lines chosen.
func touches(chosen func(editor.DiffSide, int) bool, h editor.DiffHunk) bool {
	for l := h.OldStart; l < h.OldEnd; l++ {
		if chosen(editor.DiffOld, l) {
			return true
		}
	}
	for l := h.NewStart; l < h.NewEnd; l++ {
		if chosen(editor.DiffNew, l) {
			return true
		}
	}
	return false
}

// chosenLines tells which changed lines of a diff the lines selected
// choose, and how many of them are: each line selected alone, as git add
// -p stages them, a removed line's removal and an added line's addition.
// A line edited stages as an edit with both its lines selected, as a
// drag over them selects them in a unified view.
func chosenLines(hunks []editor.DiffHunk, sel []editor.DiffLineRange) (func(editor.DiffSide, int) bool, int) {
	in := func(side editor.DiffSide, l int) bool {
		return slices.ContainsFunc(sel, func(r editor.DiffLineRange) bool { return r.Side == side && l >= r.Start && l <= r.End })
	}
	n := 0
	for _, h := range hunks {
		for l := h.OldStart; l < h.OldEnd; l++ {
			if in(editor.DiffOld, l) {
				n++
			}
		}
		for l := h.NewStart; l < h.NewEnd; l++ {
			if in(editor.DiffNew, l) {
				n++
			}
		}
	}
	return in, n
}

// applyLines is the old text of the diff d with the changes take chooses
// made: of its lines, those removed it takes go, and of the new ones,
// those added it takes come, in their change's place, each after the old
// line at its place in the change, which it would replace. Each line
// keeps its own line ending, as git add -p keeps it, and a text's last
// line, which has none, ends with ending when a line comes after it. An
// editable diff compares lines without their endings: a text that ends
// in one has a last line that is empty, which taking or not keeps the
// ending or drops it, and an empty text has no line, though its buffer
// holds an empty one. One that is not, as a staged change's, compares
// them with their endings, as git does, and has no line after a final
// ending: its last line taken keeps its own. An empty text's empty line
// pairs, in an editable diff, with the empty line after a new text's
// final ending, as git counts no line after it: that ending is then the
// last line's taken, not a line of its own.
func applyLines(d *editor.DiffState, hunks []editor.DiffHunk, take func(editor.DiffSide, int) bool, ending string) string {
	old, new, eol := d.Old, d.New, !d.Editable
	var out strings.Builder
	taken := false
	end := "" // the ending of the last line taken
	add := func(b *editor.Buffer, l int) {
		if taken {
			out.WriteString(cmp.Or(end, ending))
		}
		out.WriteString(b.Line(l))
		taken, end = true, b.LineEndingOf(l)
	}
	pos := 0
	n := old.LineCount()
	empty := n == 1 && old.Line(0) == ""
	if empty || eol && old.Line(n-1) == "" {
		n--
	}
	for _, h := range hunks {
		for l := pos; l < h.OldStart; l++ {
			add(old, l)
		}
		for i := 0; i < max(h.OldEnd-h.OldStart, h.NewEnd-h.NewStart); i++ {
			if l := h.OldStart + i; l < h.OldEnd && !take(editor.DiffOld, l) {
				add(old, l)
			}
			if l := h.NewStart + i; l < h.NewEnd && take(editor.DiffNew, l) {
				add(new, l)
			}
		}
		pos = h.OldEnd
	}
	for l := pos; l < n; l++ {
		add(old, l)
	}
	last := new.LineCount() - 1
	paired := empty && last > 0 && new.Line(last) == "" && (len(hunks) == 0 || hunks[len(hunks)-1].NewEnd <= last)
	if eol || paired {
		out.WriteString(end)
	}
	return out.String()
}

// inHunk takes the lines of a change alone, both its old and its new: as
// staging it does, or, negated, discarding or unstaging it.
func inHunk(h editor.DiffHunk) func(editor.DiffSide, int) bool {
	return func(side editor.DiffSide, l int) bool {
		if side == editor.DiffOld {
			return l >= h.OldStart && l < h.OldEnd
		}
		return l >= h.NewStart && l < h.NewEnd
	}
}

// withEnding takes, with the last line of a text, the empty line after it
// that its line ending is: so a new file's line staged alone keeps its
// ending, as git add -p stages it. The empty line selected alone still
// unstages or discards the ending alone.
func withEnding(new *editor.Buffer, take func(editor.DiffSide, int) bool) func(editor.DiffSide, int) bool {
	last := new.LineCount() - 1
	if last < 1 || new.Line(last) != "" {
		return take
	}
	return func(side editor.DiffSide, l int) bool {
		return take(side, l) || side == editor.DiffNew && l == last && take(side, last-1)
	}
}

// not negates what lines take.
func not(take func(editor.DiffSide, int) bool) func(editor.DiffSide, int) bool {
	return func(side editor.DiffSide, l int) bool { return !take(side, l) }
}
