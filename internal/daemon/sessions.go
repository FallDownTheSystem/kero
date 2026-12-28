package daemon

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"kero/internal/assistant"
	"kero/internal/proto"
	"kero/internal/settings"
)

// session is a row of the sidebar: a task's panes, in a layout. d.mu
// guards its fields.
type session struct {
	id, project, name string
	agentNamed        bool // name is an agent's (proto.Session.AgentNamed)
	created           int64
	restored          bool
	panes             []*pane
	layout            *proto.Layout
	focus, zoomed     string
	worktree          *proto.Worktree // made for it (proto.Session.Worktree)
	left              []proto.Worktree // made for it, and moved off, the first first (proto.Session.Left)
	review            *proto.PRReviewRef
	pr                *prState // its pull request and its watch (prwatch.go), nil for none
	// orchestrator, goal and parent are its part in an orchestrator's
	// tree (orchestrator.go): parent is the orchestrator's id.
	orchestrator bool
	goal, parent string
	// starting counts an orchestrator's children on their way, which its
	// limit counts as running (childRoomLocked).
	starting int
	ama      bool // Ama's (proto.Session.Ama, ama.go)
	// assistant is the id of the assistant whose session it is
	// (assistants.go), "" for none.
	assistant string
}

// state returns what the subscribers see.
func (d *Daemon) state() proto.State {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.stateLocked()
}

// stateLocked is state, with d.mu held.
func (d *Daemon) stateLocked() proto.State {
	st := proto.State{
		Projects: slices.Clone(d.projects),
		Sessions: make([]proto.Session, 0, len(d.sessions)),
		Viewed:   d.viewedID(),
		Started:  d.started.UnixMilli(),
		// The conversations' lock comes after d.mu.
		Conversations: d.convs.generation(),
		Setups:        d.setupsLocked(),
		Assistants:    d.assistantsLocked(time.Now()),
	}
	for _, s := range d.sessions {
		st.Sessions = append(st.Sessions, d.sessionInfo(s))
	}
	return st
}

// sessionInfo describes a session; d.mu is held.
func (d *Daemon) sessionInfo(s *session) proto.Session {
	info := proto.Session{
		ID: s.id, Project: s.project, Name: s.name, AgentNamed: s.agentNamed,
		Layout: s.layout.Clone(), Focus: s.focus, Zoomed: s.zoomed, Worktree: s.worktree, Review: s.review, PR: s.pr.link(),
		Orchestrator: s.orchestrator, Goal: s.goal, Parent: d.parentLocked(s), Ama: s.ama, Assistant: s.assistant,
		Panes: make([]proto.Pane, 0, len(s.panes)),
	}
	if len(s.left) > 0 {
		left := s.left[0]
		info.Left = &left
	}
	// Panes in the layout's order: left to right, top to bottom.
	order := s.layout.Panes()
	panes := slices.Clone(s.panes)
	slices.SortStableFunc(panes, func(a, b *pane) int {
		return slices.Index(order, a.info.ID) - slices.Index(order, b.info.ID)
	})
	for _, p := range panes {
		p.mu.Lock()
		pi := p.info
		pi.Command = slices.Clone(pi.Command)
		pi.Records = slices.Clone(pi.Records)
		p.mu.Unlock()
		pi.Inbox = pi.Agent != "" && d.mail.listening(pi.ID)
		info.Panes = append(info.Panes, pi)
	}
	if i := proto.Lead(info.Panes, s.focus); i >= 0 {
		info.Pane = info.Panes[i]
		info.Lead = info.Panes[i].ID
	}
	info.Created, info.Restored = s.created, s.restored
	return info
}

func (d *Daemon) findPaneLocked(id string) *pane {
	if p := d.panes[id]; p != nil {
		return p
	}
	return nil
}

// findSessionLocked finds a session by id, a unique prefix of it, its
// name, or one of its panes; d.mu is held.
func (d *Daemon) findSessionLocked(ref string) *session {
	if ref == "" {
		return nil
	}
	for _, s := range d.sessions {
		if s.id == ref {
			return s
		}
	}
	if p := d.panes[ref]; p != nil {
		return d.sessionOfLocked(p)
	}
	var found *session
	for _, s := range d.sessions {
		if strings.HasPrefix(s.id, ref) || s.name != "" && strings.EqualFold(s.name, ref) {
			if found != nil && found != s {
				return nil
			}
			found = s
		}
	}
	return found
}

func (d *Daemon) sessionOfLocked(p *pane) *session {
	for _, s := range d.sessions {
		if s.id == p.sid {
			return s
		}
	}
	return nil
}

// findPane finds a pane by its id, or a session's focused pane.
func (d *Daemon) findPane(ref string) *pane {
	d.mu.Lock()
	defer d.mu.Unlock()
	if p := d.panes[ref]; p != nil {
		return p
	}
	// A unique prefix of a pane's id.
	var found *pane
	for id, p := range d.panes {
		if ref != "" && strings.HasPrefix(id, ref) {
			if found != nil {
				found = nil
				break
			}
			found = p
		}
	}
	if found != nil {
		return found
	}
	if s := d.findSessionLocked(ref); s != nil {
		return focusedLocked(s)
	}
	return nil
}

// agentPane finds the pane an agent's hook tells of, from the hook's
// process pid: the pane whose shell runs it. An agent's service that
// panes share, as Codex's app server, runs its hooks with the
// environment of the pane that started it, and under that pane's shell
// when it started it, which names no pane to trust: then the pane is
// the one that can only be the agent's, its only pane yet to tell a
// session (or, of several, the only one in the agent's dir), else its
// only pane; away tells it. An agent that another agent runs under the
// pane's shell has no pane (runsUnderAgent).
func (d *Daemon) agentPane(pid int, agent, dir string) (found *pane, away bool) {
	d.mu.Lock()
	panes := make([]*pane, 0, len(d.panes))
	for _, p := range d.panes {
		panes = append(panes, p)
	}
	d.mu.Unlock()
	byShell := make(map[int]*pane, len(panes))
	var running, pending, inDir []*pane
	for _, p := range panes {
		p.mu.Lock()
		if p.info.Status != proto.Exited {
			if p.shellPID > 0 {
				byShell[p.shellPID] = p
			}
			if p.info.Agent == agent {
				running = append(running, p)
				if p.info.AgentSession == nil {
					pending = append(pending, p)
					if dir != "" && p.info.WorkDir() == dir {
						inDir = append(inDir, p)
					}
				}
			}
		}
		p.mu.Unlock()
	}
	// The agents between the hook and the shell, from the hook's side. The
	// hook's own process is left out: its arguments name its agent.
	var above []string
	for i := 0; i < 64 && pid > 1 && !sharedService(pid); i++ {
		if p := byShell[pid]; p != nil {
			if runsUnderAgent(above) {
				return nil, false
			}
			return p, false
		}
		if i > 0 {
			above = append(above, detectAgent(procName(pid), procArgs(pid)))
		}
		pid = procParent(pid)
	}
	if agent == "agy" {
		// It has no service, and runs its hooks itself: one under no pane's
		// shell is of an agy outside Kero's panes.
		return nil, true
	}
	switch {
	case len(pending) == 1:
		return pending[0], true
	case len(pending) > 1:
		if len(inDir) == 1 {
			return inDir[0], true
		}
	case len(running) == 1:
		return running[0], true
	}
	return nil, true
}

// runsUnderAgent tells that a hook's agent runs under another agent, as a
// Codex that Claude Code's command starts: above are the agents of the
// processes from the hook up to its pane's shell, "" for one that is none.
// Such a hook tells of no pane: the pane is the outer agent's, whose
// session and turns the inner one's would be taken for. Processes of one
// agent that start each other, as a shim and its program, are one agent.
func runsUnderAgent(above []string) bool {
	agents, last := 0, ""
	for _, a := range above {
		if a != "" && a != last {
			agents++
		}
		last = a
	}
	return agents > 1
}

// sharedService tells a process of an agent's service that panes share:
// Codex's app server as the daemon its TUIs connect to (daemon_auto_start),
// which the first pane to run Codex starts, and runs every pane's hooks.
func sharedService(pid int) bool {
	args := procArgs(pid)
	return slices.Contains(args, "app-server") && slices.Contains(args, "--managed-daemon")
}

// focusedLocked returns a session's focused pane, else its first; d.mu is
// held.
func focusedLocked(s *session) *pane {
	for _, p := range s.panes {
		if p.info.ID == s.focus {
			return p
		}
	}
	if order := s.layout.Panes(); len(order) > 0 {
		for _, p := range s.panes {
			if p.info.ID == order[0] {
				return p
			}
		}
	}
	if len(s.panes) > 0 {
		return s.panes[0]
	}
	return nil
}

func (d *Daemon) cleanDir(dir string) (string, error) {
	if dir == "" {
		return "", nil
	}
	dir = expandHome(dir)
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return "", fmt.Errorf("no directory %s", dir)
	}
	return dir, nil
}

// startPane makes a pane and starts its shell; a browser's and an
// editor's have none.
func (d *Daemon) startPane(sid string, p proto.CreateParams, dir string) (*pane, error) {
	now := time.Now().UnixMilli()
	info := proto.Pane{
		ID: newID(), Dir: dir, Command: p.Command, Status: proto.Idle, Since: now, Created: now,
		Cols: p.Cols, Rows: p.Rows,
	}
	switch {
	case p.URL != "":
		info.URL, info.Command = proto.BrowserURL(p.URL), nil
	case p.File != "":
		file, err := editorFile(p.File)
		if err != nil {
			return nil, err
		}
		// Its folder is the file's, as a shell split from it starts in.
		info.File, info.Dir, info.Command = file, filepath.Dir(file), nil
	}
	if p.Preview {
		if !info.Editor() || !proto.MarkdownFile(info.File) {
			return nil, errors.New("only a Markdown file shows a preview")
		}
		info.Preview = true
	}
	pn, err := newPane(d, sid, info)
	if err != nil || !pn.info.Terminal() {
		return pn, err
	}
	if err := pn.start(p.Command, p.Env); err != nil {
		pn.term.Close()
		return nil, err
	}
	return pn, nil
}

// editorFile is the file an editor pane is asked to show, absolute: no
// folder, and one that is, or one to make in a folder that is, which its
// first save makes.
func editorFile(path string) (string, error) {
	file := hostPath(path, "")
	st, err := os.Stat(file)
	switch {
	case errors.Is(err, os.ErrNotExist):
		if dir, err := os.Stat(filepath.Dir(file)); err != nil || !dir.IsDir() {
			return "", fmt.Errorf("no folder %s to make %s in", filepath.Dir(file), filepath.Base(file))
		}
	case err != nil:
		return "", err
	case st.IsDir():
		return "", fmt.Errorf("%s is a folder, not a file", file)
	}
	return file, nil
}

// create starts a session, or a pane of one with p.Split.
func (d *Daemon) create(p proto.CreateParams) (proto.Session, error) {
	if p.Split != "" {
		return d.split(p)
	}
	if p.Ama {
		return d.createAma(p)
	}
	if p.Assistant != "" {
		return d.createAssistantP(p)
	}
	dir, err := d.cleanDir(p.Dir)
	if err != nil {
		return proto.Session{}, err
	}
	d.mu.Lock()
	// A child goes in its orchestrator's project, under it in the
	// sidebar, while the orchestrator has room for it.
	parent, err := d.newParentLocked(p)
	if err != nil {
		d.mu.Unlock()
		return proto.Session{}, err
	}
	project := d.projectFor(p.Project, dir)
	switch {
	case parent == nil:
	case parent.assistant != "":
		// An assistant's child is of the project its folder or -p names,
		// never of the assistants' folders, which are no project's.
		if _, in := assistant.Within(dir); in || dir == "" && p.Project == "" {
			d.mu.Unlock()
			return proto.Session{}, errors.New("an assistant's child session needs its project (-p) or its folder (-d)")
		}
	case p.Parent == "" && p.Project != "" && project != parent.project:
		// Started in another project, as kero new -p asks, it is no
		// child of the orchestrator it is started from.
		parent = nil
	default:
		project = parent.project
	}
	if parent != nil {
		if err := d.childRoomLocked(parent, settings.Load().OrchestratorMaxChildren); err != nil {
			d.mu.Unlock()
			return proto.Session{}, err
		}
		parent.starting++
		defer func() {
			d.mu.Lock()
			parent.starting--
			d.mu.Unlock()
		}()
	}
	if dir == "" {
		for _, pr := range d.projects {
			if pr.ID == project {
				dir = pr.Dir
			}
		}
	}
	d.mu.Unlock()
	if p.Orchestrator {
		p.Command = orchestratorCommand(p.Command, p.Goal)
	}
	var wt *proto.Worktree
	if p.Worktree != "" {
		// In the project of the repository, where the sidebar shows it
		// under its branch's name.
		if wt, err = d.addWorktree(dir, p); err != nil {
			return proto.Session{}, err
		}
		dir = wt.Path
	}
	s := &session{id: newID(), project: project, name: strings.TrimSpace(p.Name), created: time.Now().UnixMilli(), worktree: wt, review: p.Review,
		orchestrator: p.Orchestrator, goal: strings.TrimSpace(p.Goal)}
	if parent != nil {
		s.parent = parent.id
	}
	first := p
	if wt != nil {
		// Or the setup script's terminal, which the agent waits for.
		first = d.setupFirst(wt.Path, p)
	}
	pn, err := d.startPane(s.id, first, dir)
	if err != nil {
		return proto.Session{}, err
	}
	s.panes, s.focus = []*pane{pn}, pn.info.ID
	info := d.addSession(s, p.After)
	d.log.Printf("session %s created in %s", s.id, dir)
	return info, nil
}

// addSession puts s, with its first pane, among the sessions: after the
// session after names, when it isn't "".
func (d *Daemon) addSession(s *session, after string) proto.Session {
	d.mu.Lock()
	i := len(d.sessions)
	if after != "" {
		if at := d.findSessionLocked(after); at != nil {
			i = slices.Index(d.sessions, at) + 1
		}
	}
	// A child after its orchestrator's last, as the sidebar shows them.
	if o := d.sessionByIDLocked(s.parent); o != nil {
		last := o
		if kids := d.childrenLocked(o); len(kids) > 0 {
			last = kids[len(kids)-1]
		}
		i = slices.Index(d.sessions, last) + 1
	}
	d.sessions = slices.Insert(d.sessions, i, s)
	d.projectMembershipChangedLocked("", s.project)
	for _, pn := range s.panes {
		d.panes[pn.info.ID] = pn
	}
	info := d.sessionInfo(s)
	d.mu.Unlock()
	d.changed()
	return info
}

// split starts a pane beside another, in its session; or, for a file or
// a page of a local file one of its panes shows already, focuses that
// pane instead (reuse).
func (d *Daemon) split(p proto.CreateParams) (proto.Session, error) {
	var file, page string
	switch {
	case p.File != "":
		var err error
		if file, err = editorFile(p.File); err != nil {
			return proto.Session{}, err
		}
	case p.URL != "":
		page, _ = proto.URLFile(proto.BrowserURL(p.URL))
	}
	d.mu.Lock()
	at := d.findPaneLocked(p.Split)
	var s *session
	if at != nil {
		s = d.sessionOfLocked(at)
	} else if s = d.findSessionLocked(p.Split); s != nil {
		at = focusedLocked(s)
	}
	if s == nil || at == nil {
		d.mu.Unlock()
		return proto.Session{}, fmt.Errorf("no session or pane %q", p.Split)
	}
	// The terminal a page is opened from, as an agent's kero split --url,
	// is where the page's messages go (agent.send).
	opener := ""
	if p.URL != "" && at.term != nil {
		opener = at.info.ID
	}
	if shown := showingLocked(s, file, page); shown != nil {
		d.mu.Unlock()
		if opener != "" {
			shown.mu.Lock()
			shown.info.Opener = opener
			shown.mu.Unlock()
		}
		return d.reuse(s, shown, p.Preview)
	}
	dir := at.info.Dir
	if p.Cols == 0 {
		// Half of the pane split, as a start: the view sets the size.
		p.Cols, p.Rows = at.info.Cols, at.info.Rows
		if p.Direction == "down" || p.Direction == "up" {
			p.Rows = max(p.Rows/2, 4)
		} else {
			p.Cols = max(p.Cols/2, 10)
		}
	}
	sid, atID := s.id, at.info.ID
	d.mu.Unlock()
	if p.Dir != "" {
		var err error
		if dir, err = d.cleanDir(p.Dir); err != nil {
			return proto.Session{}, err
		}
	}
	pn, err := d.startPane(sid, p, dir)
	if err != nil {
		return proto.Session{}, err
	}
	pn.info.Opener = opener
	d.mu.Lock()
	if !slices.Contains(d.sessions, s) {
		d.mu.Unlock()
		pn.close()
		return proto.Session{}, errors.New("the session closed")
	}
	if s.layout == nil {
		s.layout = &proto.Layout{Pane: s.panes[0].info.ID}
	}
	s.layout = s.layout.Split(atID, pn.info.ID, p.Direction, p.Ratio)
	s.panes = append(s.panes, pn)
	s.focus, s.zoomed = pn.info.ID, ""
	d.panes[pn.info.ID] = pn
	info := d.sessionInfo(s)
	d.mu.Unlock()
	d.changed()
	d.log.Printf("pane %s split from %s", pn.info.ID, atID)
	return info, nil
}

// showingLocked returns the pane of a session that shows file, in an
// editor, or page, a local file in a browser; nil for none, or for
// neither asked. An agent showing the user a document again, as it
// changed, is to find it where it was rather than in another split.
func showingLocked(s *session, file, page string) *pane {
	if file == "" && page == "" {
		return nil
	}
	for _, pn := range s.panes {
		pn.mu.Lock()
		info := pn.info
		pn.mu.Unlock()
		if file != "" && info.Editor() && samePath(info.File, file) {
			return pn
		}
		if page != "" && info.Browser() {
			if shown, ok := proto.URLFile(info.URL); ok && samePath(shown, page) {
				return pn
			}
		}
	}
	return nil
}

// reuse focuses a pane a split asked for again (showingLocked), in its
// session, showing a Markdown file's preview when asked to; the app
// reads the file, or reloads the page, as it changes on disk.
func (d *Daemon) reuse(s *session, pn *pane, preview bool) (proto.Session, error) {
	if preview {
		if err := pn.setPreview(true); err != nil {
			return proto.Session{}, err
		}
	}
	d.mu.Lock()
	if !slices.Contains(d.sessions, s) || !slices.Contains(s.panes, pn) {
		d.mu.Unlock()
		return proto.Session{}, errors.New("the pane closed")
	}
	id := pn.info.ID
	s.focus = id
	if s.zoomed != id {
		s.zoomed = ""
	}
	info := d.sessionInfo(s)
	d.mu.Unlock()
	d.changed()
	d.log.Printf("pane %s shown again", id)
	return info, nil
}

// samePath tells whether two absolute paths are of one file, as the
// system names them: of any case on Windows and macOS.
func samePath(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// removePane closes a pane, why telling kerod's log who or what closed it;
// its session goes with its last pane.
func (d *Daemon) removePane(id, why string) error {
	d.mu.Lock()
	p := d.panes[id]
	if p == nil {
		d.mu.Unlock()
		return fmt.Errorf("no pane %s", id)
	}
	delete(d.panes, id)
	s := d.sessionOfLocked(p)
	if s != nil {
		s.panes = slices.DeleteFunc(s.panes, func(o *pane) bool { return o == p })
		if s.layout != nil {
			// The focus goes to the neighbor taking the room.
			if s.focus == id {
				for _, dir := range []string{"left", "up", "right", "down"} {
					if n := s.layout.Neighbor(id, dir); n != "" {
						s.focus = n
						break
					}
				}
			}
			s.layout = s.layout.Remove(id)
			if s.layout.Leaf() {
				s.layout = nil
			}
		}
		if s.zoomed == id {
			s.zoomed = ""
		}
		if len(s.panes) == 0 {
			d.removeSessionLocked(s)
		} else if s.focus == id {
			s.focus = s.panes[0].info.ID
		}
	}
	d.mu.Unlock()
	p.close()
	os.Remove(d.historyPath(id))
	d.changed()
	d.log.Printf("pane %s closed %s", id, why)
	return nil
}

// removeSession closes a session and its panes.
func (d *Daemon) removeSession(ref string) error {
	_, err := d.closePanes(ref)
	return err
}

// closePanes closes a session and its panes, which it returns.
func (d *Daemon) closePanes(ref string) ([]*pane, error) {
	d.mu.Lock()
	s := d.findSessionLocked(ref)
	if s == nil {
		d.mu.Unlock()
		return nil, fmt.Errorf("no session %s", ref)
	}
	d.removeSessionLocked(s)
	d.amaSIDs.Delete(s.id)
	d.assistantSIDs.Delete(s.id)
	panes := s.panes
	for _, p := range panes {
		delete(d.panes, p.info.ID)
	}
	d.mu.Unlock()
	for _, p := range panes {
		p.close()
		os.Remove(d.historyPath(p.info.ID))
	}
	d.changed()
	d.log.Printf("session %s closed", s.id)
	return panes, nil
}

func (d *Daemon) removeSessionLocked(s *session) {
	d.sessions = slices.DeleteFunc(d.sessions, func(o *session) bool { return o == s })
	d.projectMembershipChangedLocked(s.project, "")
	d.unlinkLocked(s)
}

func (d *Daemon) moveSessionProjectLocked(s *session, project string) {
	from := s.project
	s.project = project
	d.projectMembershipChangedLocked(from, project)
}

func (d *Daemon) move(p proto.MoveParams) error {
	d.mu.Lock()
	defer func() {
		d.mu.Unlock()
		d.changed()
	}()
	s := d.findSessionLocked(p.ID)
	if s == nil {
		return fmt.Errorf("no session %s", p.ID)
	}
	if p.Project != "" {
		if s.ama {
			return errors.New("Ama's session is of no project")
		}
		if s.assistant != "" {
			return errors.New("an assistant's session is of no project")
		}
		d.moveSessionProjectLocked(s, d.projectFor(p.Project, ""))
	}
	// An orchestrator takes its children along; a child taken to another
	// project leaves its orchestrator's tree, which stays in its own. An
	// assistant's children are of any project: they stay its own.
	if s.orchestrator {
		for _, k := range d.childrenLocked(s) {
			d.moveSessionProjectLocked(k, s.project)
		}
	} else if o := d.sessionByIDLocked(d.parentLocked(s)); o != nil && o.assistant == "" && o.project != s.project {
		s.parent = ""
	}
	i := slices.Index(d.sessions, s)
	d.sessions = slices.Delete(d.sessions, i, i+1)
	// Index counts the project's sessions: insert before the one there.
	at, n := len(d.sessions), 0
	for j, o := range d.sessions {
		if o.project != s.project {
			continue
		}
		if p.Index >= 0 && n == p.Index {
			at = j
			break
		}
		n++
		at = j + 1
	}
	d.sessions = slices.Insert(d.sessions, at, s)
	return nil
}

// sameLeaves reports whether a layout shows exactly a session's panes.
func sameLeaves(l *proto.Layout, panes []*pane) bool {
	got := l.Panes()
	if len(got) != len(panes) {
		return false
	}
	for _, p := range panes {
		if !slices.Contains(got, p.info.ID) {
			return false
		}
	}
	return true
}
