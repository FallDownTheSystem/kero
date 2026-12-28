package daemon

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"kero/internal/ama"
	"kero/internal/assistant"
	"kero/internal/proto"
	"kero/internal/settings"
)

// The daemon keeps its projects and sessions in state.json, and each
// session's screen and scrollback in sessions/<id>.vt, so that after the
// daemon itself ends, as when the Mac restarts, the next one starts every
// session again where it was, with what it showed.

type savedState struct {
	Version  int             `json:"version"`
	Projects []proto.Project `json:"projects"`
	Sessions []savedSession  `json:"sessions"`
	Saved    int64           `json:"saved"`
}

type savedSession struct {
	ID         string             `json:"id"`
	Project    string             `json:"project"`
	Name       string             `json:"name,omitempty"`
	AgentNamed bool               `json:"agentNamed,omitempty"`
	Created    int64              `json:"created"`
	Layout     *proto.Layout      `json:"layout,omitempty"`
	Focus      string             `json:"focus,omitempty"`
	Panes      []savedPane        `json:"panes"`
	Worktree   *proto.Worktree    `json:"worktree,omitempty"`
	// Lefts are the worktrees made for it that it moved off; Left the one
	// that 2.1.36-fork.15 kept.
	Lefts      []proto.Worktree   `json:"lefts,omitempty"`
	Left       *proto.Worktree    `json:"left,omitempty"`
	Review     *proto.PRReviewRef `json:"review,omitempty"`
	PR         *prState           `json:"pr,omitempty"`
	// Orchestrator, Goal and Parent: its part in an orchestrator's tree.
	Orchestrator bool   `json:"orchestrator,omitempty"`
	Goal         string `json:"goal,omitempty"`
	Parent       string `json:"parent,omitempty"`
	Ama          bool   `json:"ama,omitempty"`
	Assistant    string `json:"assistant,omitempty"`
}

type savedPane struct {
	ID      string   `json:"id"`
	Dir     string   `json:"dir,omitempty"`
	Command []string `json:"command,omitempty"`
	// URL and Title are a browser pane's page; File an editor pane's file,
	// and Preview whether it shows it as it reads.
	URL     string `json:"url,omitempty"`
	Title   string `json:"title,omitempty"`
	Opener  string `json:"opener,omitempty"` // the browser's (proto.Pane's Opener)
	File    string `json:"file,omitempty"`
	Preview bool   `json:"preview,omitempty"`
	// Agent is the agent's session that ran in it, to resume, and Turn
	// where its last turn started.
	Agent   *proto.AgentSession `json:"agent,omitempty"`
	Turn    *proto.Turn         `json:"turn,omitempty"`
	Created int64               `json:"created"`
	Cols    int                 `json:"cols"`
	Rows    int                 `json:"rows"`
	// Launch is a review's whose worktree isn't made (pr_launch.go).
	Launch *savedLaunch `json:"launch,omitempty"`
}

func (d *Daemon) statePath() string { return filepath.Join(d.dir, "state.json") }

// historyPath is where a pane's history is kept, for a restore.
func (d *Daemon) historyPath(id string) string { return filepath.Join(d.dir, "sessions", id+".vt") }

func (d *Daemon) saveLoop() {
	snaps := time.NewTicker(10 * time.Second)
	defer snaps.Stop()
	for {
		select {
		case <-d.saveCh:
			time.Sleep(300 * time.Millisecond)
			d.saveState()
			d.noteConversations()
			d.saveConversations()
		case <-snaps.C:
			d.saveHistories(false)
			d.noteConversations()
			d.saveConversations()
		case <-d.quit:
			return
		}
	}
}

func (d *Daemon) saveState() {
	d.mu.Lock()
	st := savedState{Version: 2, Projects: d.projects, Saved: time.Now().UnixMilli()}
	for _, s := range d.sessions {
		ss := savedSession{ID: s.id, Project: s.project, Name: s.name, AgentNamed: s.agentNamed, Created: s.created, Layout: s.layout, Focus: s.focus, Worktree: s.worktree, Lefts: s.left, Review: s.review, PR: s.pr,
			Orchestrator: s.orchestrator, Goal: s.goal, Parent: s.parent, Ama: s.ama, Assistant: s.assistant}
		for _, p := range s.panes {
			p.mu.Lock()
			sp := savedPane{ID: p.info.ID, Dir: p.info.Dir, Command: p.info.Command, URL: p.info.URL, File: p.info.File, Preview: p.info.Preview,
				Agent: p.info.AgentSession, Turn: p.info.Turn, Created: p.info.Created, Cols: p.info.Cols, Rows: p.info.Rows}
			if p.info.Browser() {
				sp.Title, sp.Opener = p.info.Title, p.info.Opener
			}
			if p.launch != nil {
				sp.Launch = p.launch.saved(p.info.Launch)
			}
			ss.Panes = append(ss.Panes, sp)
			p.mu.Unlock()
		}
		st.Sessions = append(st.Sessions, ss)
	}
	st.Sessions = append(st.Sessions, d.unrestored...)
	data, err := json.MarshalIndent(st, "", "  ")
	d.mu.Unlock()
	if err != nil {
		return
	}
	writeAtomic(d.statePath(), data)
}

// saveHistories writes the panes' histories that changed, or all.
func (d *Daemon) saveHistories(force bool) {
	d.mu.Lock()
	panes := make([]*pane, 0, len(d.panes))
	for _, p := range d.panes {
		panes = append(panes, p)
	}
	d.mu.Unlock()
	for _, p := range panes {
		if h := p.history(force); h != nil {
			writeAtomic(d.historyPath(p.info.ID), h)
		}
	}
}

func writeAtomic(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// restore starts again the sessions of the last daemon, which ended
// without closing them.
func (d *Daemon) restore() {
	data, err := os.ReadFile(d.statePath())
	if err != nil {
		return
	}
	var st savedState
	if json.Unmarshal(data, &st) != nil {
		return
	}
	d.projects = st.Projects
	// The projects left without sessions start their clocks now: those
	// whose sessions this start does not bring back, and, the first time a
	// kerod that keeps EmptySince loads them, those empty before. That is
	// written at once, so the next start finds the clocks already running.
	defer func() {
		d.mu.Lock()
		changed := d.restoreProjectClocksLocked(time.Now().UnixMilli())
		d.mu.Unlock()
		if changed {
			d.save()
		}
	}()
	set := settings.Load()
	if !set.RestoreSessions {
		// The projects stay; the sessions of the last daemon do not.
		return
	}
	when := time.UnixMilli(st.Saved).Format("Mon Jan 2 15:04")
	for _, ss := range st.Sessions {
		s := &session{id: ss.ID, project: ss.Project, name: ss.Name, agentNamed: ss.AgentNamed, created: ss.Created, restored: true, focus: ss.Focus, worktree: ss.Worktree, left: ss.Lefts, review: ss.Review, pr: ss.PR,
			orchestrator: ss.Orchestrator, goal: ss.Goal, parent: ss.Parent, ama: ss.Ama, assistant: ss.Assistant}
		if ss.Left != nil {
			s.left = append(s.left, *ss.Left)
		}
		args := roleArgs(set, s.ama, s.orchestrator)
		if s.assistant != "" {
			if a, ok := d.assistantDef(s.assistant); ok {
				d.assistantSIDs.Store(s.id, a.ID)
				s.name, args = a.Name, a.AgentArgs
				// Its instructions as its definition and this Kero write
				// them, before its agent resumes and reads them.
				assistant.Prepare(a)
			} else {
				// An assistant removed while kerod was down: its session
				// comes back as one of no assistant's.
				s.assistant = ""
			}
		}
		if s.ama {
			d.markAma(s.id)
			// Its instructions as this Kero writes them, before its agent
			// resumes and reads them.
			ama.Prepare()
		}
		for _, sp := range ss.Panes {
			if p := d.restorePane(s.id, sp, when, set.ResumeAgents, args); p != nil {
				s.panes = append(s.panes, p)
				d.panes[p.info.ID] = p
			}
		}
		if len(s.panes) == 0 {
			if len(ss.Panes) > 0 {
				d.unrestored = append(d.unrestored, ss)
				d.log.Printf("session %s not restored; kept for the next start", ss.ID)
			}
			continue
		}
		if sameLeaves(ss.Layout, s.panes) {
			s.layout = ss.Layout
		} else {
			for _, p := range s.panes[1:] {
				if s.layout == nil {
					s.layout = &proto.Layout{Pane: s.panes[0].info.ID}
				}
				s.layout = s.layout.Split(s.panes[0].info.ID, p.info.ID, "right", 0.5)
			}
		}
		d.sessions = append(d.sessions, s)
		d.log.Printf("session %s restored, %d panes", s.id, len(s.panes))
	}
}

// restorePane starts a pane of the last daemon again, under its
// scrollback, in its directory, with the agent it ran resumed; a browser
// pane comes back on its page, which the app loads, and an editor pane on
// its file, which the app reads: one gone since says so.
// args are the settings' arguments for its agent's role (roleArgs).
func (d *Daemon) restorePane(sid string, sp savedPane, when string, resumeAgents bool, args string) *pane {
	now := time.Now().UnixMilli()
	if sp.URL != "" || sp.File != "" {
		p, _ := newPane(d, sid, proto.Pane{
			ID: sp.ID, Dir: sp.Dir, URL: sp.URL, File: sp.File, Preview: sp.Preview, Title: sp.Title, Opener: sp.Opener, Status: proto.Idle, Since: now,
			Created: sp.Created, Restored: true,
		})
		return p
	}
	var command []string
	var reason string
	if resumeAgents || sp.Agent == nil {
		command, reason = resumeCommandWithReason(sp.Agent)
		command = withArgs(command, args)
	} else {
		sp.Agent = nil
		reason = "agent resumption disabled"
	}
	p, err := newPane(d, sid, proto.Pane{
		ID: sp.ID, Dir: sp.Dir, Command: sp.Command, Status: proto.Idle, Since: now,
		Created: sp.Created, Cols: sp.Cols, Rows: sp.Rows, Restored: true, AgentSession: sp.Agent, Turn: sp.Turn,
	})
	if err != nil {
		d.log.Printf("restoring %s: %v", sp.ID, err)
		return nil
	}
	// What the session showed, down to where its cursor was, with the
	// new shell under it: what a program drew below the cursor, as an
	// agent's status bar, goes, rather than show under the new shell's
	// prompt. History carries no modes and no cursor to undo.
	if h, err := os.ReadFile(d.historyPath(sp.ID)); err == nil && len(h) > 0 {
		p.term.Feed(h)
		p.term.Feed([]byte("\x1b[2m── restored · session ended " + when + " ──\x1b[0m\r\n"))
	}
	if sp.Launch != nil {
		d.restoreLaunch(p, *sp.Launch)
		return p
	}
	// The shell alone: what ran in it may not want to run again unasked.
	// But an agent's conversation, which only waits for the user.
	if err := p.start(command, nil); err != nil {
		d.log.Printf("restoring %s: %v", sp.ID, err)
		p.term.Close()
		return nil
	}
	if reason != "" {
		d.log.Printf("pane %s restored as shell: %s", sp.ID, reason)
	}
	p.dirty = true
	return p
}

// resumeCommand is the command that resumes an agent's session, nil for
// none: the user's (settings' Resume), a line for the shell to run as it
// runs the user's own commands and functions, else the agent's own.
func resumeCommand(a *proto.AgentSession) []string {
	command, _ := resumeCommandWithReason(a)
	return command
}

// resumeCommandWithReason also explains a shell fallback without including
// the agent's name or conversation ID in the diagnostic.
func resumeCommandWithReason(a *proto.AgentSession) ([]string, string) {
	if a == nil {
		return nil, "no agent session recorded"
	}
	if !agentSessionRe.MatchString(a.ID) {
		return nil, "invalid agent session ID"
	}
	if !resumable(a) {
		return nil, "unsupported agent"
	}
	set := settings.Load()
	if p := set.Resume(a.Agent); p != nil && strings.TrimSpace(*p) != "" {
		line := strings.TrimSpace(*p)
		// {{session}} too, as a template writes it. The id is letters,
		// digits, - and _ alone (agentSessionRe): nothing for the shell.
		line = strings.ReplaceAll(line, "{"+settings.SessionPlaceholder+"}", settings.SessionPlaceholder)
		if strings.Contains(line, settings.SessionPlaceholder) {
			line = strings.ReplaceAll(line, settings.SessionPlaceholder, a.ID)
		} else {
			line += " " + a.ID
		}
		return []string{line}, ""
	}
	return agentResume(a), ""
}

// resumable tells an agent's session that a resume can start: one of an
// agent Kero resumes, by an id that is safe on a command line.
func resumable(a *proto.AgentSession) bool { return agentResume(a) != nil }

// agentResume is the agent's own command that resumes its session.
func agentResume(a *proto.AgentSession) []string {
	if a == nil || !agentSessionRe.MatchString(a.ID) {
		return nil
	}
	switch a.Agent {
	case "claude":
		return []string{"claude", "--resume", a.ID}
	case "codebuddy":
		return []string{"codebuddy", "--resume", a.ID}
	case "codex":
		return []string{"codex", "resume", a.ID}
	case "pi", "omp", "opencode", "pig":
		return []string{a.Agent, "--session", a.ID}
	case "agy":
		return []string{"agy", "--conversation", a.ID}
	}
	return nil
}

var agentSessionRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
