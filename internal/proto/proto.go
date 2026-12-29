// Package proto is the wire protocol between kerod, the daemon that owns
// every session's pseudo-terminal, and its clients: the app and the kero
// CLI.
//
// A client connects to the daemon's Unix socket and sends one JSON line,
// a Hello. A control connection then exchanges JSON lines: requests,
// their responses, and, once subscribed, events. An attach connection
// streams one session's terminal as binary frames (see frame.go).
package proto

import (
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
	"unicode"

	"github.com/egoist/mygo"
)

// Version changes whenever the protocol changes in a way the other side
// can't ignore: a client refuses a daemon of another version, which it
// offers to restart. A new optional field, which the other side leaves
// out or skips, doesn't change it.
const Version = 3

// Hello opens a connection.
type Hello struct {
	Kind    string `json:"kind"` // "control" or "attach"
	Version int    `json:"version"`
	// Attach only.
	Session string `json:"session,omitempty"`
	Cols    int    `json:"cols,omitempty"`
	Rows    int    `json:"rows,omitempty"`
	// Who connects, which `kero __bridge` adds to the Hello of a remote
	// client's stream, for `kero clients`: the SSH client's address, how it
	// came (ssh, wsl), and what the client said it is (MuxHello.Client).
	Peer   string `json:"peer,omitempty"`
	Via    string `json:"via,omitempty"`
	Client string `json:"client,omitempty"`
}

// Welcome answers a Hello.
type Welcome struct {
	Version int   `json:"version"`
	PID     int   `json:"pid"`
	Started int64 `json:"started"` // unix ms
	// App is the version of Kero that kerod runs (App.Version): after an
	// update it is the version before, until kerod restarts.
	App string `json:"app,omitempty"`
	// Build fingerprints the code kerod runs (build.Daemon): an update
	// that leaves it as it was needs no restart. An earlier kerod, or the
	// server build's, tells none.
	Build string `json:"build,omitempty"`
	Error string `json:"error,omitempty"`
	// Attach only: the size of the snapshot that follows.
	Cols int `json:"cols,omitempty"`
	Rows int `json:"rows,omitempty"`
}

// Request is a call on a control connection.
type Request struct {
	ID     int64  `json:"id"`
	Method string `json:"method"`
	Params any    `json:"params,omitempty"`
}

// Message is what the daemon writes on a control connection: a response
// (ID set) or an event (Event set).
type Message struct {
	ID     int64  `json:"id,omitempty"`
	Result any    `json:"result,omitempty"`
	Error  string `json:"error,omitempty"`

	Event string `json:"event,omitempty"` // "state", "select", "action", "notice", "browser", "review", "delivery"
	State *State `json:"state,omitempty"`
	// Select asks the app to show a session ("kero focus").
	Select string `json:"select,omitempty"`
	// Action asks the app to run one of its actions ("kero do"), with
	// Args, when the user allows Remote Control.
	Action string            `json:"action,omitempty"`
	Args   map[string]string `json:"args,omitempty"`
	// Notice is a program's desktop notification, to show as it is.
	Notice *Notice `json:"notice,omitempty"`
	// Browser asks the app to do something on a browser pane's page
	// ("kero browser"), which it answers with browser.answer.
	Browser *BrowserRequest `json:"browser,omitempty"`
	// Review tells a pull request's draft review changed, for the app to
	// ask for it anew where it shows it.
	Review *PRReviewRef `json:"review,omitempty"`
	// Delivery tells a message's delivery to an agent (agent.send).
	Delivery *Delivery `json:"delivery,omitempty"`
	// Ama tells a select, action or browser request of Ama's (its
	// $KERO_AMA, checked by kerod), which needs no Remote Control.
	Ama bool `json:"ama,omitempty"`
}

// Notice is a desktop notification a program in a session sent.
type Notice struct {
	Session string `json:"session"`
	// Pane is the pane whose program sent it.
	Pane  string `json:"pane,omitempty"`
	Title string `json:"title,omitempty"`
	Body  string `json:"body"`
}

// Status is what a session is doing, as the sidebar shows it.
type Status string

const (
	// Idle: at a prompt, or a program waiting quietly.
	Idle Status = "idle"
	// Working: a program is busy, as an agent thinking or a build.
	Working Status = "working"
	// Waiting: a program needs the user: it asked a question, rang the
	// bell or posted a notification.
	Waiting Status = "waiting"
	// Failed: a program reported it failed and stopped (OSC 7501 error),
	// until the user looks or types.
	Failed Status = "error"
	// Exited: the session's shell ended.
	Exited Status = "exited"
)

// Record is a program's report of its status, as OSC 7501 (program
// status) sends it: one per id, the root's id "".
type Record struct {
	ID    string `json:"id,omitempty"`
	State string `json:"state"`          // idle, working, done, blocked, error
	Kind  string `json:"kind,omitempty"` // blocked: permission, question, auth
	// Progress is 0–100, or -1 when unknown.
	Progress int    `json:"progress"`
	App      string `json:"app,omitempty"`
	Title    string `json:"title,omitempty"`
	Msg      string `json:"msg,omitempty"`
	Updated  int64  `json:"updated"`
}

// State is everything the daemon knows, which it sends whole on every
// change: there are tens of sessions, not thousands.
type State struct {
	Projects []Project `json:"projects"`
	Sessions []Session `json:"sessions"`
	// Viewed is the session a client shows in a focused window.
	Viewed  string `json:"viewed,omitempty"`
	Started int64  `json:"started"` // unix ms, the daemon's start
	// Conversations counts the changes to the conversations kerod
	// remembers that show in the sidebar, for the app to ask for them
	// anew (the conversations method) rather than have them in every
	// state.
	Conversations uint64 `json:"conversations,omitempty"`
	// Setups are the setups of worktrees kero made, under way or just
	// ended, as progress cards show them.
	Setups []WorktreeSetup `json:"setups,omitempty"`
	// Assistants are the user's assistants, of this kerod (assistants.go
	// in the daemon), with how each stands.
	Assistants []Assistant `json:"assistants,omitempty"`
}

// Project groups sessions, usually those of one repository.
type Project struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Dir  string `json:"dir,omitempty"`
	// EmptySince is when the project last came to have no sessions, in
	// Unix milliseconds: 0 while it has sessions, or not known yet. kerod
	// starts it on a new project, on the close of its last session, and,
	// for a project empty when kerod first keeps it, on that load.
	EmptySince int64 `json:"emptySince,omitempty"`
	// Inactive is a project the user put among the inactive ones; its
	// first session takes it out again.
	Inactive bool `json:"inactive,omitempty"`
	// Dirs are the project's additional directories, absolute, of its
	// host, in the order added: other repositories the project works on
	// from Dir's, whose pull requests the Review tab lists too. kerod
	// replaces the slice on a change, never writes into it.
	Dirs []string `json:"dirs,omitempty"`
}

// IsInactive reports the project's effective sidebar section. An unknown clock
// from an older daemon does not make an empty project inactive.
func (p Project) IsInactive(sessionCount int, now time.Time) bool {
	return p.ID != "" && sessionCount == 0 && (p.Inactive || p.EmptySince > 0 && now.Sub(time.UnixMilli(p.EmptySince)) > 7*24*time.Hour)
}

// CanChangeSection requires an empty project and a daemon that tracks its clock.
func (p Project) CanChangeSection(sessionCount int) bool {
	return p.ID != "" && sessionCount == 0 && p.EmptySince > 0
}

// Pane is a terminal the daemon keeps running: a shell in a
// pseudo-terminal, one of a session's; or, with a URL, a browser, or with
// a File, an editor, which the app shows and the daemon only keeps the
// place and page or file of.
type Pane struct {
	ID    string `json:"id"`
	Title string `json:"title,omitempty"` // set by the program (OSC 0/2), or the page
	// URL is the page a browser pane shows, as the app last told: set,
	// the pane runs no shell.
	URL string `json:"url,omitempty"`
	// Opener is the terminal pane that opened a browser pane's page, as
	// an agent's kero split --url does, or showed it again: where its
	// page's messages go (agent.send).
	Opener string `json:"opener,omitempty"`
	// File is the file an editor pane shows, absolute, of the host: set,
	// the pane runs no shell.
	File string `json:"file,omitempty"`
	// Preview shows an editor pane's Markdown file as it reads, in place
	// of its text: kerod keeps it, for kero split --preview and kero do
	// pane.preview to set, and a restore to bring back.
	Preview bool     `json:"preview,omitempty"`
	Dir     string   `json:"dir,omitempty"` // the shell's working directory
	Command []string `json:"command,omitempty"`
	// Process is the foreground program, "" while the shell is.
	Process string `json:"process,omitempty"`
	// ProcessDir is the foreground program's working directory, as a
	// worktree a coding agent went into, while it is not the shell's.
	ProcessDir string `json:"processDir,omitempty"`
	// Agent names the coding agent running in the foreground, when known.
	Agent string `json:"agent,omitempty"`
	// Runtime names the interpreter of a foreground script, as "node",
	// when Process is the script's name.
	Runtime string `json:"runtime,omitempty"`
	// Shell is the name of the pane's shell, as "fish".
	Shell string `json:"shell,omitempty"`

	Status Status `json:"status"`
	// Unread: something happened that the user has not seen: the work
	// ended, the program asked something, or the shell exited.
	Unread bool `json:"unread,omitempty"`
	// Message is the last notification's text, while Waiting, or what a
	// program reported with its status.
	Message string `json:"message,omitempty"`
	// Kind is what a program waits for (OSC 7501): permission, question
	// or auth.
	Kind string `json:"kind,omitempty"`
	// Progress is a program's progress, 0–100, or -1 when unknown.
	Progress int `json:"progress"`
	// Records are the status reports of the programs (OSC 7501), when
	// they sent some, by id.
	Records []Record `json:"records,omitempty"`
	// Since is when the status last changed (unix ms).
	Since int64 `json:"since"`
	// Activity is when the program last wrote (unix ms).
	Activity int64 `json:"activity"`
	Created  int64 `json:"created"`
	ExitCode int   `json:"exitCode,omitempty"`
	// CommandExit is the exit status of the command the pane started
	// with, once it ended and the pane went on with its shell.
	CommandExit *int `json:"commandExit,omitempty"`
	// AgentSession is the coding agent's own session, as its hook told
	// (kero hook), while the agent runs: what a restore resumes.
	AgentSession *AgentSession `json:"agentSession,omitempty"`
	// Restored: the daemon restarted (as after a reboot) and this pane's
	// shell was started again in its directory, under its old scrollback.
	Restored bool `json:"restored,omitempty"`
	// Launch is set while the pane waits for its worktree, or when that
	// failed; nil once its shell started. Message tells its progress.
	Launch *Launch `json:"launch,omitempty"`
	Cols   int     `json:"cols"`
	Rows   int     `json:"rows"`
	PID    int     `json:"pid,omitempty"`
	// Inbox tells that a listener of its agent's (kero inbox: Claude
	// Code's monitor, Pi's and OMP's extension) takes Kero's messages for
	// it, which are typed into its prompt only without one.
	Inbox bool `json:"inbox,omitempty"`
	// Git is the git worktree the pane works in (WorkDir), nil for none,
	// or while the configuration's git-status is off.
	Git *GitInfo `json:"git,omitempty"`
	// Turn is where the pane's agent last started working: a snapshot of
	// its worktree, which its changes since are of.
	Turn *Turn `json:"turn,omitempty"`
	// SlotWait is the pane's place in the queue for a slot of
	// heavy-slots, 1 for the next, while one of its builds or test runs
	// waits for one: 0 for none waiting.
	SlotWait int `json:"slotWait,omitempty"`
}

// GitInfo is a git worktree's branch and changes, as kerod last found
// them. kerod replaces it whole, never changing one it sent.
type GitInfo struct {
	Root     string `json:"root"`             // the worktree's top level
	Branch   string `json:"branch,omitempty"` // "" when detached
	Head     string `json:"head,omitempty"`   // the commit, "" before the first
	Upstream string `json:"upstream,omitempty"`
	Ahead    int    `json:"ahead,omitempty"`
	Behind   int    `json:"behind,omitempty"`
	// Default is the repository's default branch: origin's HEAD, else
	// main or master.
	Default string `json:"default,omitempty"`
	// Linked is whether Root is a linked worktree, not the main checkout.
	Linked bool `json:"linked,omitempty"`
	// Files changed since HEAD, untracked ones too, and the lines they
	// add and remove.
	Files   int `json:"files,omitempty"`
	Added   int `json:"added,omitempty"`
	Removed int `json:"removed,omitempty"`
	// Staged counts the files the index changed since HEAD.
	Staged int `json:"staged,omitempty"`
	// State is an operation in progress: merge, rebase, cherry-pick or
	// revert.
	State string `json:"state,omitempty"`
}

// Turn is a snapshot of a worktree, as an agent's turn started from it.
type Turn struct {
	Tree string `json:"tree"` // the tree's id
	Root string `json:"root"` // the worktree's
	At   int64  `json:"at"`   // unix ms
}

// AgentSession is a coding agent's session: Claude Code's or Codex's,
// by its id.
type AgentSession struct {
	Agent string `json:"agent"` // "claude", "codex", "pi" or "opencode"
	ID    string `json:"id"`
}

// Conversation is a coding agent's conversation that ran in one of
// kerod's panes, as kerod remembers it after the pane is gone, to resume
// (kero history, kero resume).
type Conversation struct {
	Agent string `json:"agent"` // as AgentSession's
	ID    string `json:"id"`
	Dir   string `json:"dir,omitempty"` // where the agent worked
	// Project is the project of the session it ran in, Name that
	// session's name, the user's or an agent's, and Title what the
	// agent titled the conversation.
	Project string `json:"project,omitempty"`
	Name    string `json:"name,omitempty"`
	Title   string `json:"title,omitempty"`
	Started int64  `json:"started"` // unix ms
	Updated int64  `json:"updated"` // when it last ran
	// Session and Pane run it now; "" when none does.
	Session string `json:"session,omitempty"`
	Pane    string `json:"pane,omitempty"`
	// Archived: the user moved it to the sidebar's Archived, until it
	// runs again.
	Archived bool `json:"archived,omitempty"`
	// Parent is the orchestrator whose child its session last was, which
	// resuming it, while that orchestrator is open, makes it again.
	Parent string `json:"parent,omitempty"`
}

// Label is what to call a conversation: its session's name, else its
// title, else its directory's name.
func (c *Conversation) Label() string {
	switch {
	case c.Name != "":
		return c.Name
	case c.Title != "":
		return c.Title
	case c.Dir != "":
		return DirName(c.Dir)
	}
	return c.Agent
}

// AgentNames are the coding agents' names as they show them.
var AgentNames = map[string]string{"claude": "Claude Code", "codex": "Codex", "codebuddy": "CodeBuddy Code", "pi": "Pi", "pig": "PiG", "opencode": "OpenCode", "agy": "Antigravity CLI"}

// Session is a row of the sidebar: one task, with its terminals, its
// panes, side by side. Its Pane fields are those of its lead pane, the
// one that most needs the user (see Lead), so that a session reads as one.
type Session struct {
	Pane
	ID      string `json:"id"` // the session's, not the lead pane's
	Project string `json:"project"`
	Name    string `json:"name,omitempty"` // set by the user, or an agent
	// AgentNamed tells a Name an agent gave, for its conversation: the
	// next conversation in the session's first pane names it anew.
	AgentNamed bool `json:"agentNamed,omitempty"`
	// Panes are the session's terminals; Layout arranges them, nil for
	// the first alone.
	Panes  []Pane  `json:"panes"`
	Layout *Layout `json:"layout,omitempty"`
	// Lead is the pane the session's status comes from; Focus the pane
	// the user was in last; Zoomed the pane that fills the session, or "".
	Lead   string `json:"lead,omitempty"`
	Focus  string `json:"focus,omitempty"`
	Zoomed string `json:"zoomed,omitempty"`
	// Worktree is the linked git worktree kero made for the session to
	// work in, nil for none.
	Worktree *Worktree `json:"worktree,omitempty"`
	// Left is the worktree kero made for the session that it moved off
	// (HandoffParams), the first of them, until the user says whether it
	// stays or goes (LeftParams); nil for none.
	Left *Worktree `json:"left,omitempty"`
	// Review is the pull request the session was started to review, from
	// the Review view; nil for any other session.
	Review *PRReviewRef `json:"review,omitempty"`
	// PR is the pull request the session works on, found by its branch or
	// linked by hand, and how it stands (SessionPR); nil for none.
	PR *SessionPR `json:"pr,omitempty"`
	// Orchestrator: the session's agent plans the work and starts other
	// sessions for it, its children, which Kero reports on to it; Goal is
	// what the user gave it to reach. Parent is the orchestrator a child
	// belongs to, "" for a session of none: one level alone, so an
	// orchestrator has none.
	Orchestrator bool   `json:"orchestrator,omitempty"`
	Goal         string `json:"goal,omitempty"`
	Parent       string `json:"parent,omitempty"`
	// Ama marks the session of Ama, the app's helper agent: of no project,
	// in a folder of its own (AmaDir), which the sidebar lists apart, and
	// which kerod keeps one of.
	Ama bool `json:"ama,omitempty"`
	// Assistant is the id of the assistant whose session it is
	// (Assistant): of no project, in the assistant's folder, one for each.
	Assistant string `json:"assistant,omitempty"`
}

// Worktree is a linked git worktree kero made for a session: Path checks
// out Branch, which started from Base, in the repository whose main
// checkout is Main.
type Worktree struct {
	Path   string `json:"path"`
	Branch string `json:"branch"`
	Base   string `json:"base,omitempty"`
	Main   string `json:"main"`
}

// Losses writes what removing the worktree would lose, in English, as
// "3 files changed"; "" for nothing. Its branch stays unless merged, and
// keeps its commits.
func (wc *WorktreeCheck) Losses() string {
	switch {
	case wc.Files == 1:
		return "1 file changed"
	case wc.Files > 1:
		return fmt.Sprintf("%d files changed", wc.Files)
	}
	return ""
}

// PaneByID returns a pane of the session, or nil.
func (s *Session) PaneByID(id string) *Pane {
	for i := range s.Panes {
		if s.Panes[i].ID == id {
			return &s.Panes[i]
		}
	}
	return nil
}

// FocusPane returns the pane the user was in last, else the first.
func (s *Session) FocusPane() *Pane {
	if p := s.PaneByID(s.Focus); p != nil {
		return p
	}
	if len(s.Panes) > 0 {
		return &s.Panes[0]
	}
	return nil
}

// urgency orders statuses by how much they need the user.
func urgency(p *Pane) int {
	switch {
	case p.Status == Waiting:
		return 5
	case p.Status == Failed:
		return 4
	case p.Status == Exited && p.Unread:
		return 3
	case p.Unread:
		return 2
	case p.Status == Working:
		return 1
	}
	return 0
}

// Lead returns the pane a session's status comes from: the one that most
// needs the user, the focused one among equals.
func Lead(panes []Pane, focus string) int {
	best := -1
	for i := range panes {
		if best < 0 || urgency(&panes[i]) > urgency(&panes[best]) ||
			urgency(&panes[i]) == urgency(&panes[best]) && panes[i].ID == focus {
			best = i
		}
	}
	return best
}

// InTree orders sessions as the sidebar shows them: each orchestrator's
// children right after it, in their order, whatever order they come in;
// a child whose orchestrator isn't among them stays where it is. ids
// tells a session's id and its Parent.
func InTree[S any](ss []S, ids func(S) (id, parent string)) []S {
	present := make(map[string]bool, len(ss))
	for _, s := range ss {
		id, _ := ids(s)
		present[id] = true
	}
	kids := map[string][]S{}
	for _, s := range ss {
		if _, p := ids(s); p != "" && present[p] {
			kids[p] = append(kids[p], s)
		}
	}
	out := make([]S, 0, len(ss))
	for _, s := range ss {
		id, p := ids(s)
		if p != "" && present[p] {
			continue
		}
		out = append(out, s)
		out = append(out, kids[id]...)
	}
	return out
}

// PaneName is the name to show for a pane: the title a program in the
// foreground set, else the program, else the shell, else its directory's
// name.
func (p *Pane) PaneName() string {
	if p.Editor() {
		return DirName(p.File)
	}
	if p.Browser() {
		if t := strings.TrimSpace(p.Title); t != "" {
			return t
		}
		if p.URL == BlankURL {
			return "browser"
		}
		return URLHost(p.URL)
	}
	if p.Process != "" {
		if t := CleanTitle(p.Title); t != "" && !looksLikePath(t) {
			return t
		}
		return p.Process
	}
	if p.Shell != "" {
		return p.Shell
	}
	if p.Dir != "" {
		if p.Dir == Home() {
			return "~"
		}
		return DirName(p.Dir)
	}
	return "shell"
}

// Browser reports whether the pane is a browser's.
func (p *Pane) Browser() bool { return p.URL != "" }

// Editor reports whether the pane is a file's editor.
func (p *Pane) Editor() bool { return p.File != "" }

// Terminal reports whether the pane is a terminal's, a shell's: neither a
// browser's nor an editor's, which the app shows alone.
func (p *Pane) Terminal() bool { return !p.Browser() && !p.Editor() }

// WorkDir is where the pane works: the foreground program's directory,
// else the shell's.
func (p *Pane) WorkDir() string {
	if p.ProcessDir != "" {
		return p.ProcessDir
	}
	return p.Dir
}

// What names a session the user or an agent didn't (settings'
// session-name).
const (
	// NameFocused: the program in the pane the user is in, else the
	// lead's: a shell alone names nothing its directory doesn't.
	NameFocused = "focused"
	NameLead    = "lead"   // the program in the pane that most needs the user
	NameFolder  = "folder" // the first pane's directory, whatever runs
)

// DisplayName is the name to show for a session: the user's or an agent's,
// else the title a program in the foreground set, else its directory's
// name; from, one of the Name constants, picks the pane it comes from.
func (s *Session) DisplayName(from string) string {
	if s.Name != "" {
		return s.Name
	}
	p := &s.Pane
	switch from {
	case NameFolder:
		if len(s.Panes) > 0 {
			p = &s.Panes[0]
		}
		p = &Pane{Dir: p.Dir}
	case NameLead:
	default:
		if f := s.FocusPane(); f != nil && f.Process != "" {
			p = f
		}
	}
	if p.Process != "" {
		if t := CleanTitle(p.Title); t != "" && !looksLikePath(t) {
			return t
		}
		if p.Agent != "" {
			return p.Agent
		}
	}
	// A session of browsers or editors alone goes by its page or file:
	// beside a terminal, one names it no more than a shell does.
	if !p.Terminal() && !s.hasTerminal() {
		return p.PaneName()
	}
	if p.Dir != "" {
		if p.Dir == Home() {
			return "~"
		}
		return DirName(p.Dir)
	}
	return "shell"
}

func (s *Session) hasTerminal() bool {
	for i := range s.Panes {
		if s.Panes[i].Terminal() {
			return true
		}
	}
	return false
}

// CleanTitle strips the status glyphs agents put before their titles:
// spinners (braille, stars) and bullets, and what agy puts there: how many
// questions wait for the user, and its name.
func CleanTitle(t string) string {
	t = strings.TrimSpace(t)
	for {
		r, size := firstRune(t)
		if size == 0 || !isTitleGlyph(r) {
			break
		}
		t = strings.TrimSpace(t[size:])
	}
	if m := agyTitleRe.FindStringSubmatch(t); m != nil {
		if m[1] == "" {
			return AgentNames["agy"]
		}
		return m[1]
	}
	return t
}

var agyTitleRe = regexp.MustCompile(`^(?:\d+ needs? you · )?Antigravity CLI(?: · (.+))?$`)

// TitleBusy reports whether a title shows a spinner, as agents' titles do
// while they work: a braille pattern, or a spinner's star.
func TitleBusy(t string) bool {
	r, _ := firstRune(strings.TrimSpace(t))
	return r > 0x2800 && r <= 0x28FF || strings.ContainsRune("◐◓◑◒", r)
}

func firstRune(s string) (rune, int) {
	for _, r := range s {
		return r, len(string(r))
	}
	return 0, 0
}

func isTitleGlyph(r rune) bool {
	switch {
	case r >= 0x2800 && r <= 0x28FF: // braille spinners
		return true
	case r >= 0x2700 && r <= 0x27BF: // dingbats: ✳ ✶ ✻ ✽ ✓ ✗
		return true
	case r >= 0x25A0 && r <= 0x25FF: // geometric shapes: ◇ ◆ ● ◐
		return true
	case r >= 0x2600 && r <= 0x26FF: // misc symbols: ⚡ ☐
		return true
	case strings.ContainsRune("·•*✦✧⏺⏵>»", r):
		return true
	}
	return false
}

// DirName is a directory's last element, whichever system's it is: the
// app shows a Windows host's C:\src\kero as kero on a Mac, where
// filepath.Base doesn't split at a backslash.
func DirName(dir string) string {
	t := strings.TrimRight(dir, `/\`)
	if i := strings.LastIndexAny(t, `/\`); i >= 0 && i < len(t)-1 && !strings.HasSuffix(t, ":") {
		return t[i+1:]
	}
	if t != "" && !strings.HasSuffix(t, ":") {
		return t
	}
	return dir
}

// MarkdownFile tells a file of Markdown, which previews, by its name.
func MarkdownFile(name string) bool {
	name = strings.ToLower(name)
	for _, ext := range []string{".md", ".markdown", ".mdown", ".mkd"} {
		if strings.HasSuffix(name, ext) {
			return true
		}
	}
	return false
}

func looksLikePath(t string) bool {
	return strings.HasPrefix(t, "/") || strings.HasPrefix(t, "~") || strings.Contains(t, "@") && strings.Contains(t, ":") ||
		windowsPath(t) || consoleTitle(t)
}

// windowsPath tells a path of a drive: C:\Users.
func windowsPath(t string) bool {
	return len(t) > 2 && t[1] == ':' && (t[2] == '\\' || t[2] == '/')
}

// consoleTitle tells the title Windows gives a console, its program's
// path, after "Administrator: " in the user's language when it is
// elevated, and before " - ping" while cmd.exe runs a command:
// "管理员: C:\Program Files\PowerShell\7\pwsh.exe".
func consoleTitle(t string) bool {
	i := strings.Index(t, `:\`)
	if i < 1 || !windowsPath(t[i-1:]) {
		return false
	}
	if prefix := strings.TrimSpace(t[:i-1]); prefix != "" && !strings.HasSuffix(prefix, ":") {
		return false
	}
	exe, _, _ := strings.Cut(t[i-1:], " - ")
	return strings.HasSuffix(strings.ToLower(exe), ".exe")
}

// ShortDir writes a directory with ~ for the home directory.
func ShortDir(dir string) string {
	home := Home()
	if home != "" && Within(dir, home) {
		return "~" + dir[len(home):]
	}
	return dir
}

// Within reports whether path is dir or in it. Windows' paths are of any
// case.
func Within(path, dir string) bool {
	if len(path) < len(dir) || dir == "" {
		return false
	}
	head := path[:len(dir)]
	if runtime.GOOS == "windows" {
		if !strings.EqualFold(head, dir) {
			return false
		}
	} else if head != dir {
		return false
	}
	rest := path[len(dir):]
	return rest == "" || os.IsPathSeparator(rest[0]) || os.IsPathSeparator(dir[len(dir)-1])
}

// Home returns the user's home directory.
func Home() string {
	h, _ := os.UserHomeDir()
	return h
}

// Name names kero's directories: "kero", or "kero-dev" for a development
// build, so that it runs a daemon, sessions and settings of its own beside
// the installed Kero.
func Name() string {
	if mygo.IsDev() {
		return "kero-dev"
	}
	return "kero"
}

// Dir returns kero's directory: $KERO_HOME, else
// ~/Library/Application Support/kero (~/.config/kero on Linux,
// %AppData%\kero on Windows), of Name. The app, the daemon and the CLI of
// a build share it.
func Dir() string {
	if d := os.Getenv("KERO_HOME"); d != "" {
		return d
	}
	base, err := os.UserConfigDir()
	if err != nil {
		base = filepath.Join(Home(), ".config")
	}
	return filepath.Join(base, Name())
}

// SocketPath returns the daemon's socket: $KERO_SOCKET, else kerod.sock in
// Dir.
func SocketPath() string {
	if s := os.Getenv("KERO_SOCKET"); s != "" {
		return s
	}
	p := filepath.Join(Dir(), "kerod.sock")
	if len(p) > 100 {
		// Past what a Unix socket's address holds (104 bytes on macOS):
		// a short path of the user's, named after the directory.
		h := fnv.New32a()
		h.Write([]byte(Dir()))
		if runtime.GOOS == "windows" {
			// Its temporary directory is the user's.
			return filepath.Join(os.TempDir(), fmt.Sprintf("kero-%08x.sock", h.Sum32()))
		}
		p = fmt.Sprintf("/tmp/kero-%d-%08x.sock", os.Getuid(), h.Sum32())
	}
	return p
}

// StopEvent names the event that asks the daemon of a pid to stop on
// Windows, where it has no signals.
func StopEvent(pid int) string { return fmt.Sprintf(`Local\kerod-stop-%d`, pid) }

// Ago writes how long ago a time was, as the sidebar shows it: "now",
// "4m", "2h", "3d".
func Ago(ms int64, now time.Time) string {
	if ms == 0 {
		return ""
	}
	d := now.Sub(time.UnixMilli(ms))
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return itoa(int(d/time.Minute)) + "m"
	case d < 24*time.Hour:
		return itoa(int(d/time.Hour)) + "h"
	case d < 7*24*time.Hour:
		return itoa(int(d/(24*time.Hour))) + "d"
	}
	return itoa(int(d/(7*24*time.Hour))) + "w"
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

// Params of the control methods.
type (
	CreateParams struct {
		// Split, a session or a pane, makes a pane beside that pane (the
		// session's focused one) instead of a session; Direction is
		// where: right (the default), down, left or up, and Ratio the
		// share of the new pane, 0.5 when zero.
		Split     string  `json:"split,omitempty"`
		Direction string  `json:"direction,omitempty"`
		Ratio     float64 `json:"ratio,omitempty"`

		Project string   `json:"project,omitempty"` // id or name; "" the first
		Name    string   `json:"name,omitempty"`
		Dir     string   `json:"dir,omitempty"` // "" the project's, else home
		Command []string `json:"command,omitempty"`
		Env     []string `json:"env,omitempty"`
		// URL makes a browser pane showing it, instead of a shell; File an
		// editor pane of the file, absolute, of the host.
		// Preview shows File, of Markdown, as it reads (Pane's Preview).
		// A split of a File or a URL of a local file a pane of the
		// session shows already focuses that pane instead.
		URL     string `json:"url,omitempty"`
		File    string `json:"file,omitempty"`
		Preview bool   `json:"preview,omitempty"`
		After   string `json:"after,omitempty"` // put it after this session
		Cols    int    `json:"cols,omitempty"`
		Rows    int    `json:"rows,omitempty"`
		// Worktree starts the session in a linked git worktree of its own
		// of Dir's repository, on a new branch of this name from Base: the
		// repository's default branch when "", "HEAD" for Dir's. An
		// existing branch no worktree has is checked out as it is.
		Worktree string `json:"worktree,omitempty"`
		Base     string `json:"base,omitempty"`
		// PushRemote and PushBranch are where the worktree's new branch
		// pushes, as a review's to its pull request's branch: none for a
		// branch of its own name.
		PushRemote string `json:"pushRemote,omitempty"`
		PushBranch string `json:"pushBranch,omitempty"`
		// StackOn is the branch the worktree's new branch is stacked on,
		// which its pull request goes into (GitOpParams.StackOn).
		StackOn string `json:"stackOn,omitempty"`
		// Review marks the session as the review of a pull request
		// (Session.Review).
		Review *PRReviewRef `json:"review,omitempty"`
		// Orchestrator starts an orchestrator (Session.Orchestrator),
		// working towards Goal: its agent, Command or else the
		// default-agent setting's, starts on the role prompt (the
		// orchestrator-prompt setting). It has no parent.
		Orchestrator bool   `json:"orchestrator,omitempty"`
		Goal         string `json:"goal,omitempty"`
		// Parent is the orchestrator the session is a child of; NoParent
		// for none. By is the session that asks for it, as an agent's kero
		// new runs in: one an orchestrator, or a child of one, starts a
		// child of that orchestrator, unless Parent says otherwise.
		Parent string `json:"parent,omitempty"`
		By     string `json:"by,omitempty"`
		// Ama makes the session Ama's (Session.Ama), in place of the one
		// there is, which closes once this one started.
		Ama bool `json:"ama,omitempty"`
		// Assistant makes the session that of the assistant of this id
		// (Session.Assistant), in place of the one it has.
		Assistant string `json:"assistant,omitempty"`
	}
	// OrchestratorParams make session ID an orchestrator, or with Off an
	// ordinary session again, whose children become top-level sessions;
	// Goal, when set, is its new goal.
	OrchestratorParams struct {
		ID   string  `json:"id"`
		Off  bool    `json:"off,omitempty"`
		Goal *string `json:"goal,omitempty"`
	}
	// ParentParams makes session ID a child of orchestrator Parent, or of
	// By's orchestrator when Parent is "", or with NoParent of none
	// (rpc parent): a link an orchestrator repairs, or makes, after the
	// session started.
	ParentParams struct {
		ID     string `json:"id"`
		Parent string `json:"parent,omitempty"`
		By     string `json:"by,omitempty"`
	}
	IDParams struct {
		ID string `json:"id"`
	}
	// ClosePaneParams closes pane ID (pane.close); By tells who, for
	// kerod's log: the app, or kero close and the pane it ran in. An
	// older client tells none.
	ClosePaneParams struct {
		ID string `json:"id"`
		By string `json:"by,omitempty"`
	}
	// CloseParams closes a session; RemoveWorktree removes the worktree
	// kero made for it too, unless another session works in it, and
	// unless changes it would lose (WorktreeCheck.Files) need Force.
	// Worktree is the worktree the user was asked of, when one was: the
	// session's own by now being another, as after a move, stays.
	// By is the pane that asks, as an agent's kero close: a child its
	// own orchestrator closes isn't reported to it as closed.
	CloseParams struct {
		ID             string `json:"id"`
		RemoveWorktree bool   `json:"removeWorktree,omitempty"`
		Worktree       string `json:"worktree,omitempty"`
		Force          bool   `json:"force,omitempty"`
		By             string `json:"by,omitempty"`
	}
	// WorktreeCheck is what removing a session's worktree would lose:
	// Files changed, untracked ones too, and Unpushed commits on neither
	// its base nor a remote. Merged: its base has its branch, which goes
	// with it. Shared: another session works in it, which keeps it.
	WorktreeCheck struct {
		Worktree
		Files    int  `json:"files"`
		Unpushed int  `json:"unpushed"`
		Merged   bool `json:"merged"`
		Shared   bool `json:"shared"`
	}
	RenameParams struct {
		ID   string `json:"id"`
		Name string `json:"name"`
		// By is the pane the rename comes from, when one does: a name
		// from a pane running an agent is the agent's.
		By string `json:"by,omitempty"`
	}
	MoveParams struct {
		ID      string `json:"id"`
		Project string `json:"project,omitempty"`
		Index   int    `json:"index"` // within the project; -1 last
	}
	// SendParams send Data to a pane, as typed or, with Paste, pasted,
	// bracketed when the program asks, so that its newlines do not run it
	// line by line, as they would an agent's prompt. With Submit, kerod
	// presses Enter after the paste, as an agent takes it, and answers
	// Submitted; with Sync too, SubmittedSync once it did, and the agent
	// started on it or never would, so that a wait for the agent to
	// finish starts after it began.
	SendParams struct {
		ID     string `json:"id"`
		Data   string `json:"data"`
		Paste  bool   `json:"paste,omitempty"`
		Submit bool   `json:"submit,omitempty"`
		Sync   bool   `json:"sync,omitempty"`
	}
	// ReadParams read a pane's screen; with Reply, its agent's last reply
	// instead, from the agent's transcript.
	ReadParams struct {
		ID         string `json:"id"`
		Scrollback bool   `json:"scrollback,omitempty"`
		Lines      int    `json:"lines,omitempty"`
		Reply      bool   `json:"reply,omitempty"`
	}
	ViewParams struct {
		ID string `json:"id"` // "" when no window shows a session
	}
	// DoParams run an action of the app (kero do). Token is $KERO_AMA of
	// the caller, which kerod gives Ama's panes alone: with it, the app
	// takes the action without Remote Control (Message.Ama).
	DoParams struct {
		Action string            `json:"action"`
		Args   map[string]string `json:"args,omitempty"`
		Token  string            `json:"token,omitempty"`
	}
	// FocusParams show a session in the app (kero focus); Token as
	// DoParams'.
	FocusParams struct {
		Session string `json:"session"`
		Pane    string `json:"pane"`
		Token   string `json:"token,omitempty"`
	}
	LayoutParams struct {
		Session string  `json:"session"`
		Layout  *Layout `json:"layout"`
	}
	// PageParams tell the page a browser pane shows, as the app's user
	// went to it (pane.page).
	PageParams struct {
		ID    string `json:"id"`
		URL   string `json:"url"`
		Title string `json:"title,omitempty"`
	}
	// FileParams give an editor pane another file to show (pane.file):
	// absolute, of the host, as CreateParams' File.
	FileParams struct {
		ID   string `json:"id"`
		File string `json:"file"`
	}
	// PreviewParams show an editor pane's Markdown file as it reads, or
	// its text again (pane.preview).
	PreviewParams struct {
		ID      string `json:"id"`
		Preview bool   `json:"preview"`
	}
	// BrowserParams ask a browser pane's page to do something (browser),
	// which the app showing it does.
	BrowserParams struct {
		ID string `json:"id"`
		// Op is what to do: open, back, forward, reload, text, html,
		// snapshot, click, type, wait, eval, screenshot, cookies,
		// console, network or emulate.
		Op       string `json:"op"`
		Selector string `json:"selector,omitempty"`
		// Ref names the element a snapshot gave a ref, in place of a
		// selector.
		Ref string `json:"ref,omitempty"`
		// Text is the URL to open, the text to type or wait for, the
		// script to evaluate, or what to do with cookies: save or load.
		Text  string `json:"text,omitempty"`
		Enter bool   `json:"enter,omitempty"` // press Enter after typing
		// Domain keeps the cookies saved to those of a domain and its
		// subdomains.
		Domain string `json:"domain,omitempty"`
		// Cookies are the cookies to load.
		Cookies []Cookie `json:"cookies,omitempty"`
		// Storage is the sites' storage to load with them, which cookies
		// import took of the user's browser.
		Storage []SiteStorage `json:"storage,omitempty"`
		// Clear empties the console's or the network's log once read.
		Clear bool `json:"clear,omitempty"`
		// Request is the number the network's log gave the request whose
		// response body to read (network, Text "body").
		Request int `json:"request,omitempty"`
		// Emulate is what emulate sets: the device, its viewport, the
		// user agent or the network, as Text says.
		Emulate *Emulation `json:"emulate,omitempty"`
		// Timeout is how long to wait for the element, or the page to
		// load, in ms: 0 for the app's default.
		Timeout int64 `json:"timeout,omitempty"`
		// Token is the caller's $KERO_AMA, as DoParams'.
		Token string `json:"token,omitempty"`
	}
	// BrowserRequest is a browser call as kerod hands it to the app: Req
	// is what the app answers it by, and Pane the browser pane's id; Ama,
	// that Ama asks (Message.Ama), its token checked and gone.
	BrowserRequest struct {
		Req  int64  `json:"req"`
		Pane string `json:"pane"`
		Ama  bool   `json:"ama,omitempty"`
		BrowserParams
	}
	// BrowserResult is what the page answered: text for text, html,
	// snapshot and eval, an image for screenshot, the cookies saved.
	BrowserResult struct {
		Text    string   `json:"text,omitempty"`
		PNG     []byte   `json:"png,omitempty"`
		Cookies []Cookie `json:"cookies,omitempty"`
		// Console and Network are the page's logs, Body a response's
		// body, and Emulation what emulate set.
		Console   []ConsoleEntry   `json:"console,omitempty"`
		Network   []NetworkRequest `json:"network,omitempty"`
		Body      []byte           `json:"body,omitempty"`
		Emulation *Emulation       `json:"emulation,omitempty"`
	}
	// ConsoleEntry is a line of a browser pane's console: what the page
	// logged, or an error it threw or the browser told of.
	ConsoleEntry struct {
		Time int64 `json:"time"` // unix ms
		// Level is error, warning, info or debug.
		Level string `json:"level"`
		// Source is console for console.*, exception for an uncaught
		// error, rejection for a promise none caught, or the browser's
		// own: network, security, deprecation, violation, ...
		Source string `json:"source"`
		Text   string `json:"text"`
		// URL, Line and Column are where it came from, from 1.
		URL    string   `json:"url,omitempty"`
		Line   int      `json:"line,omitempty"`
		Column int      `json:"column,omitempty"`
		Stack  []string `json:"stack,omitempty"`
	}
	// NetworkRequest is a request of a browser pane's page, as its
	// network's log keeps it.
	NetworkRequest struct {
		ID     int    `json:"id"` // the log's number of it
		Method string `json:"method"`
		URL    string `json:"url"`
		// Type is the browser's: Document, Stylesheet, Script, XHR,
		// Fetch, Image, Font, ...
		Type       string `json:"type,omitempty"`
		Status     int    `json:"status,omitempty"`
		StatusText string `json:"statusText,omitempty"`
		MIMEType   string `json:"mimeType,omitempty"`
		// Error is why it failed: net::ERR_…, a CORS error, or what
		// blocked it.
		Error string `json:"error,omitempty"`
		Time  int64  `json:"time"` // unix ms it was sent
		// Duration is how long it took, in ms; Size how many bytes it
		// took to load, headers too.
		Duration  float64 `json:"duration"`
		Size      int64   `json:"size"`
		FromCache bool    `json:"fromCache,omitempty"`
		Pending   bool    `json:"pending,omitempty"`
	}
	// Emulation is the device and network a browser pane's page is shown
	// as, by kero browser emulate: zero, as it is.
	Emulation struct {
		Device string `json:"device,omitempty"`
		// Width and Height are the viewport's, in CSS pixels, Scale the
		// device's pixels to one; Mobile lays the page out as a phone
		// does, with its meta viewport, and Touch has it take touches.
		Width     int     `json:"width,omitempty"`
		Height    int     `json:"height,omitempty"`
		Scale     float64 `json:"scale,omitempty"`
		Mobile    bool    `json:"mobile,omitempty"`
		Touch     bool    `json:"touch,omitempty"`
		UserAgent string  `json:"userAgent,omitempty"`
		// Network is offline, a preset's name, or none; Latency (ms),
		// Download and Upload (bytes a second) its numbers.
		Network  string  `json:"network,omitempty"`
		Latency  float64 `json:"latency,omitempty"`
		Download float64 `json:"download,omitempty"`
		Upload   float64 `json:"upload,omitempty"`
	}
	// Cookie is a cookie of the browser panes' pages, in the shape of
	// Playwright's storage state.
	Cookie struct {
		Name  string `json:"name"`
		Value string `json:"value"`
		// Domain is the host the cookie goes to, or with a leading dot,
		// the domain whose subdomains get it too.
		Domain string `json:"domain"`
		Path   string `json:"path"`
		// Expires is when the cookie expires, in Unix seconds: -1 for one
		// that lasts until the app quits.
		Expires  float64 `json:"expires"`
		HTTPOnly bool    `json:"httpOnly"`
		Secure   bool    `json:"secure"`
		SameSite string  `json:"sameSite"` // Strict, Lax or None
	}
	// BrowserAnswer answers a BrowserRequest (browser.answer): a result,
	// or why there is none.
	BrowserAnswer struct {
		Req    int64          `json:"req"`
		Result *BrowserResult `json:"result,omitempty"`
		Error  string         `json:"error,omitempty"`
	}
	NotifyParams struct {
		ID    string `json:"id"`
		Title string `json:"title,omitempty"`
		Body  string `json:"body,omitempty"`
	}
	WaitParams struct {
		ID string `json:"id"`
		// Status waits for one of these; empty waits for the session to
		// stop working: idle, waiting or exited.
		Status []Status `json:"status,omitempty"`
		// Exit waits instead for the command the pane started with to
		// end (CommandExit), or for its shell to.
		Exit    bool  `json:"exit,omitempty"`
		Timeout int64 `json:"timeout,omitempty"` // ms; 0 waits as long as it takes
	}
	// ReportParams carry a program's status report to pane ID, as the
	// body of an OSC 7501 after "7501;": kero report sends it so when it
	// has no terminal to write it to, as under an agent's shell tool.
	ReportParams struct {
		ID     string `json:"id"`
		Report string `json:"report"`
	}
	// AgentSessionParams tell a pane's agent's session (kero hook).
	// The pane is the one whose shell runs PID, the hook's process, else
	// the one that can only be the agent's: an agent's service that panes
	// share, as Codex's app server, runs hooks under none.
	AgentSessionParams struct {
		PID     int    `json:"pid"`
		Agent   string `json:"agent"`
		Session string `json:"session"`
		Dir     string `json:"dir,omitempty"` // the agent's, to tell its pane by
	}
	// SlotParams ask kerod for a slot of heavy-slots, for a build or a
	// test run (kero hook, kero lock heavy), or give one back. The pane is
	// Pane, else the one that runs the agent's Session, else as
	// AgentSessionParams' is; Key names the slot, the agent's tool call,
	// to give back by. Wait is how long to wait for it, in milliseconds,
	// 0 for as long as the connection stays; Conn holds it while the
	// connection stays, as kero lock does, rather than till Key's release
	// or the turn's end.
	SlotParams struct {
		Pane    string `json:"pane,omitempty"`
		PID     int    `json:"pid,omitempty"`
		Agent   string `json:"agent,omitempty"`
		Session string `json:"session,omitempty"`
		Dir     string `json:"dir,omitempty"`
		Key     string `json:"key,omitempty"`
		Command string `json:"command,omitempty"`
		Wait    int64  `json:"wait,omitempty"`
		Conn    bool   `json:"conn,omitempty"`
	}
	// SlotResult is how a slot's ask went: Off, heavy-slots is 0 or the
	// pane is none of Kero's, so nothing waits; Got, the slot is held;
	// else the wait ran out. Waited is how long it waited, in
	// milliseconds.
	SlotResult struct {
		Off    bool  `json:"off,omitempty"`
		Got    bool  `json:"got,omitempty"`
		Waited int64 `json:"waited,omitempty"`
	}
	// TurnParams tell that a pane's agent ended its turn (kero hook, of an
	// agent's Stop hook or a plugin's event), the pane found as
	// AgentSessionParams' is, else by the agent's session. End is how:
	// TurnDone, TurnInterrupted or TurnFailed. Reply is the turn's last
	// reply, its text, when HasReply; Background what still runs after
	// the turn, as "1 shell, 1 monitor", when HasBackground; Error, a
	// failed turn's error. BySession: only the pane that runs Session is
	// the one, as for a hook run with no pane's environment, which may be
	// of an agent outside Kero. At is when the hook started, unix ms, which
	// orders it against the pane's other turns, as async hooks may come
	// late; an older kero sends none. pane.prompted takes them too, of a
	// prompt the agent was given (its UserPromptSubmit hook), End unset.
	// Take: the hook can have the agent go on with a message, so it takes
	// what waits for it (TurnResult).
	TurnParams struct {
		PID           int    `json:"pid"`
		BySession     bool   `json:"bySession,omitempty"`
		Agent         string `json:"agent"`
		Session       string `json:"session"`
		Dir           string `json:"dir,omitempty"`
		End           string `json:"end"`
		Reply         string `json:"reply,omitempty"`
		HasReply      bool   `json:"hasReply,omitempty"`
		Background    string `json:"background,omitempty"`
		HasBackground bool   `json:"hasBackground,omitempty"`
		Error         string `json:"error,omitempty"`
		At            int64  `json:"at,omitempty"`
		Take          bool   `json:"take,omitempty"`
	}
	// TurnResult is what pane.turn gives a hook that asked to Take: the
	// messages the agent is to go on with, as one, "" for none. The hook
	// calls pane.taken on the same connection once it gave them; they wait
	// again when the connection ends without.
	TurnResult struct {
		Message string `json:"message,omitempty"`
	}
	// ConversationParams names a conversation (Conversation), to resume
	// in a session after After, of Cols and Rows, to forget, or to
	// archive or not, as Archived.
	// ConversationParams name a conversation; to resume it, Ama resumes
	// it as Ama's session (CreateParams' Ama).
	ConversationParams struct {
		Agent    string `json:"agent"`
		ID       string `json:"id"`
		Ama      bool   `json:"ama,omitempty"`
		After    string `json:"after,omitempty"`
		Cols     int    `json:"cols,omitempty"`
		Rows     int    `json:"rows,omitempty"`
		Archived bool   `json:"archived,omitempty"`
		// Parent and By are CreateParams': the session resuming it is a
		// child as kero new's is; else of the orchestrator it last was a
		// child of (Conversation.Parent), while that is open.
		Parent string `json:"parent,omitempty"`
		By     string `json:"by,omitempty"`
	}
	// SearchParams asks for the conversations a query finds in the agents'
	// histories (conversation.search), the Limit best; Preview asks for
	// more of each one's messages that it finds, to show it open.
	SearchParams struct {
		Query   string `json:"query"`
		Limit   int    `json:"limit,omitempty"`
		Preview bool   `json:"preview,omitempty"`
	}
	// SearchResult is what a search found: its best Hits, of Matched in
	// all, among the Indexed conversations, while Indexing reads Done of
	// Todo histories that changed. Terms are the query's words as found,
	// in lower case, for the app to mark in the titles.
	SearchResult struct {
		Hits     []SearchHit `json:"hits"`
		Matched  int         `json:"matched"`
		Indexed  int         `json:"indexed"`
		Indexing bool        `json:"indexing,omitempty"`
		Done     int         `json:"done,omitempty"`
		Todo     int         `json:"todo,omitempty"`
		Terms    []string    `json:"terms,omitempty"`
	}
	// SearchHit is a conversation a search found, as kerod remembers it
	// when it ran in Kero, with how many times the user wrote in it, and
	// the messages that have the query's words. Score ranks it among the
	// hits of every host's search.
	SearchHit struct {
		Conversation
		Turns    int       `json:"turns"`
		Score    float64   `json:"score"`
		Snippets []Snippet `json:"snippets,omitempty"`
	}
	// Snippet is a part of a message, the user's or the agent's: Marks are
	// the byte ranges of Text, start and end in turn, that the query found.
	Snippet struct {
		User  bool   `json:"user,omitempty"`
		Text  string `json:"text"`
		Marks []int  `json:"marks,omitempty"`
	}
	// AgentSessionResult is the pane told of, and its session; Away: the
	// agent runs under none of kero's shells, and so do its commands; New:
	// no hook told of this session in the pane before.
	AgentSessionResult struct {
		Pane    string `json:"pane"`
		Session string `json:"session"`
		Away    bool   `json:"away,omitempty"`
		New     bool   `json:"new,omitempty"`
	}
	// ProjectParams name a project (ID), its name, and a directory: the
	// project's own (project.create), or an additional one
	// (project.addDir, project.removeDir).
	ProjectParams struct {
		ID   string `json:"id,omitempty"`
		Name string `json:"name,omitempty"`
		Dir  string `json:"dir,omitempty"`
	}
	MoveProjectParams struct {
		ID    string `json:"id"`
		Index int    `json:"index"`
	}
	// ProjectInactiveParams puts a project among the inactive ones, or
	// takes it out (project.setInactive).
	ProjectInactiveParams struct {
		ID       string `json:"id"`
		Inactive bool   `json:"inactive"`
	}
	ReadResult struct {
		Text string `json:"text"`
	}

	// GitParams ask about a pane's worktree, since a base: "turn" (its
	// Turn), "head" or "branch" (where HEAD left the default branch); or
	// of a file, between sides: "staged" (HEAD to the index), "unstaged"
	// (the index to the working tree), or "rev" (From to To).
	// Path and OldPath name a file, slash-separated from the worktree's
	// root, the file of a rename was OldPath in the base.
	GitParams struct {
		Pane    string `json:"pane"`
		Base    string `json:"base"`
		Path    string `json:"path,omitempty"`
		OldPath string `json:"oldPath,omitempty"`
		// Known is the hash of the file's text the client has (GitText),
		// which git.file then sends again only when it changed.
		Known string `json:"known,omitempty"`
		// From and To are the sides of base "rev" (GitFile's).
		From string `json:"from,omitempty"`
		To   string `json:"to,omitempty"`
		// Dir is a folder of the repository to ask of in place of a
		// pane, for git.branches and git.worktrees: a project with no
		// session has no pane; and, for base "rev", of a pull request's
		// repository, which wins over Pane's (a project's additional
		// directory).
		Dir string `json:"dir,omitempty"`
	}
	// GitChanges are the files changed since a base.
	GitChanges struct {
		Root string `json:"root"`
		// BaseName is what the base is to show: "HEAD", or the default
		// branch's name for "branch"; "" for a turn.
		BaseName string    `json:"baseName,omitempty"`
		Files    []GitFile `json:"files"`
	}
	GitFile struct {
		Path    string `json:"path"`
		OldPath string `json:"oldPath,omitempty"`
		// Status is added, modified, deleted, renamed, or type (a file
		// that became a link, or one that stopped being one).
		Status  string `json:"status"`
		Added   int    `json:"added,omitempty"`
		Removed int    `json:"removed,omitempty"`
		Binary  bool   `json:"binary,omitempty"`
		// From and To are the sides a commit's file is shown between, as
		// git.file takes them for base "rev": tree-ishes, or none (":none").
		From string `json:"from,omitempty"`
		To   string `json:"to,omitempty"`
	}
	// GitText is a file's text in the base and now. Same: as Known, so
	// nothing else is sent. Index is the hash of the index's text, when a
	// side is the index's; Mixed, that a side's lines end both in \r\n and
	// in \n, which an edit of a change would make all one.
	GitText struct {
		Old    string `json:"old,omitempty"`
		New    string `json:"new,omitempty"`
		Hash   string `json:"hash"`
		Index  string `json:"index,omitempty"`
		Same   bool   `json:"same,omitempty"`
		Binary bool   `json:"binary,omitempty"`
		Large  bool   `json:"large,omitempty"`
		Patch  string `json:"patch,omitempty"`
		Mixed  bool   `json:"mixed,omitempty"`
	}
	// GitWriteParams write a file of a pane's worktree back as it was in
	// part (git.revert): Text, when its content still hashes to Hash.
	// Anyway writes it while an agent works there, as the user said to.
	GitWriteParams struct {
		Pane   string `json:"pane"`
		Base   string `json:"base"`
		Path   string `json:"path"`
		Hash   string `json:"hash"`
		Text   string `json:"text"`
		Anyway bool   `json:"anyway,omitempty"`
	}
)

// Submitted is kerod's answer to a send with Submit, which an older one,
// pasting alone, answers true to; SubmittedSync its answer to one with
// Sync too, once it pressed Enter, which a kerod that knows no Sync
// answers Submitted to at once.
const (
	Submitted     = "submitted"
	SubmittedSync = "submitted-sync"
)

// How a turn ended, as TurnParams' End tells it.
const (
	TurnDone        = "done"
	TurnInterrupted = "interrupted"
	TurnFailed      = "failed"
)

// AgentSendParams send a message to a coding agent (agent.send), as the
// fork's Send to Session…, review's Send to Agent and the page bridge
// (window.kero.send) do, labelled with where it comes from.
//
// To is the agent's pane, or a session, which stands for its agent's
// pane. Empty, From's opener takes it: the pane that opened From's page
// with kero split --url. From is the pane the message comes from, to
// tell of its delivery (Delivery), "" for none.
//
// Mode is how: "push" gives it to the agent once the agent is at its
// prompt, through the agent's own way in or typed in, as PR watch does; "wait" keeps it for the agent to take
// with kero browser wait-message, From's; "" pushes it, unless an agent
// waits for From's messages already.
type AgentSendParams struct {
	To    string `json:"to,omitempty"`
	From  string `json:"from,omitempty"`
	Label string `json:"label,omitempty"`
	Text  string `json:"text"`
	Mode  string `json:"mode,omitempty"`
	// URL and Title are the page's, of a message from one, which the
	// label tells too: wait-message's JSON has them apart.
	URL   string `json:"url,omitempty"`
	Title string `json:"title,omitempty"`
	// ToParent sends it to the orchestrator of From's session, as kero
	// report --to-parent does, with the next report of its children's
	// states (Session.Parent), in place of To.
	ToParent bool `json:"toParent,omitempty"`
	// User tells that the user sent it, as a page's picks, Send to
	// Session… or review's Send to Agent: it reaches the agent as the
	// user's own prompt, never as an event beside the user's turns (a
	// listener without InboxParams.Turns), which an agent rightly takes
	// for no word of the user's.
	User bool `json:"user,omitempty"`
}

// NoParent is CreateParams' Parent of a session that is to be no child,
// though it is started from one.
const NoParent = "none"

// AgentSendResult tells how a message went: State is "delivered", typed
// in already, or taken by an agent waiting; "queued", to be typed in once
// the agent is at its prompt; or "waiting", kept for wait-message. To is
// the agent's pane, "" for one kept.
type AgentSendResult struct {
	ID    int64  `json:"id"`
	To    string `json:"to,omitempty"`
	State string `json:"state"`
}

// AgentMessage is a message for an agent, as kero browser wait-message
// returns it.
type AgentMessage struct {
	ID    int64  `json:"id"`
	From  string `json:"from,omitempty"`
	Label string `json:"label,omitempty"`
	URL   string `json:"url,omitempty"`
	Title string `json:"title,omitempty"`
	Text  string `json:"text"`
	At    int64  `json:"at"` // unix ms
}

// Prompt is the message as the agent reads it: its label, then its text.
func (m AgentMessage) Prompt() string {
	if m.Label == "" {
		return m.Text
	}
	return "Kero: message from " + OneLine(m.Label) + ":\n\n" + m.Text
}

// Quoted is s in double quotes as written, for a label to name a title or
// a name with: unlike %q, it leaves a Windows path's backslashes alone. On
// one line, with its own " made ', it cannot end the quote or the label.
func Quoted(s string) string {
	return `"` + strings.ReplaceAll(OneLine(s), `"`, "'") + `"`
}

// OneLine is s with its runs of spaces, line breaks and other control
// characters made one space, trimmed.
func OneLine(s string) string {
	return strings.Join(strings.FieldsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
}

// MessageParams wait for the next message to a browser pane's agent
// (browser.message), Timeout ms at most, 0 for as long as it takes.
type MessageParams struct {
	ID      string `json:"id"`
	Timeout int64  `json:"timeout,omitempty"`
}

// InboxParams wait for the next of the messages Kero has for a terminal
// pane's agent (agent.inbox), as code of Kero's running in the agent does
// (kero inbox): Timeout ms at most, 0 for as long as it takes. Back is a
// message it took and could not give its agent, which then waits first
// again, for the next way to it; no wait follows. Turns tells that the
// listener gives each message to its agent as a turn of the user's, as
// the extension in Pi and OMP does; without it, as Claude Code's monitor,
// as an event of the agent's own, which gets no message the user sent
// (AgentSendParams.User).
type InboxParams struct {
	Pane    string `json:"pane"`
	Timeout int64  `json:"timeout,omitempty"`
	Back    string `json:"back,omitempty"`
	Turns   bool   `json:"turns,omitempty"`
}

// InboxMessage is what agent.inbox gives: the messages waiting, as one
// prompt; "" when the wait timed out.
type InboxMessage struct {
	Text string `json:"text,omitempty"`
}

// Delivery tells the app that a message from pane From reached its agent,
// or never will (State "failed", Error why), for the app to tell the page
// it came from.
type Delivery struct {
	ID    int64  `json:"id"`
	From  string `json:"from"`
	To    string `json:"to,omitempty"`
	State string `json:"state"` // delivered, failed
	Error string `json:"error,omitempty"`
}
