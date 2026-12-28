// Package settings is kero's settings: one file, settings.json in kero's
// directory, that the app writes from its Settings window and kerod reads
// as it starts panes, so that the shell, its environment and the
// scrollback apply to new panes at once.
package settings

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"kero/internal/adblock"
	"kero/internal/proto"
	"kero/internal/remote"
)

// Settings are the user's choices. The zero value of a field is never a
// choice of its own: Load fills defaults in.
type Settings struct {
	// General
	NewSessionDir     string `json:"newSessionDir"`     // "current", "project", "home" or "custom", NewSessionPath
	NewSessionPath    string `json:"newSessionPath"`    // the folder new sessions start in when NewSessionDir is "custom", as ~/… or absolute
	SessionName       string `json:"sessionName"`       // what names an unnamed session: proto.NameFocused, NameLead or NameFolder
	SidebarRows       string `json:"sidebarRows"`       // "detailed", two lines a session, or "compact", one
	SidebarCount      bool   `json:"sidebarCount"`      // a project's header shows how many sessions it holds
	FocusFollowsMouse bool   `json:"focusFollowsMouse"` // a pane the pointer enters takes the focus
	ConfirmClose      bool   `json:"confirmClose"`      // before closing a pane a program runs in
	RestoreSessions   bool   `json:"restoreSessions"`   // after kerod restarts, as after a reboot
	ResumeAgents      bool   `json:"resumeAgents"`      // as it restores sessions: the agents' own
	SessionHistory    bool   `json:"sessionHistory"`    // the sidebar lists the agents' ended conversations
	QuitConfirm       bool   `json:"quitConfirm"`       // tell, the first time, that quitting keeps sessions
	AppIcon           string `json:"appIcon"`           // macOS: AppIcons; elsewhere the icon is always in the notification area
	KeepAwake         string `json:"keepAwake"`         // one of KeepAwakeModes: while the computer is kept from sleeping

	// Appearance
	Appearance string `json:"appearance"` // "system", "light" or "dark"
	Language   string `json:"language"`   // "system", or one of Languages
	Vibrancy   bool   `json:"vibrancy"`   // the window's material under the wash
	AppFont    string `json:"appFont"`    // the family of the app's own text, "" the system's
	// SessionsSide is the window's side the sessions' sidebar takes, "left"
	// or "right": the Explorer, the side panel of Changes and Files, takes
	// the other.
	SessionsSide string `json:"sessionsSide"`
	// ExplorerFolder is what the Explorer's header shows of its folder:
	// "hidden", "folder" its name, "full" its path, or "fit" the most of
	// those that fits; PaneFolder what a pane's header shows of its.
	ExplorerFolder string `json:"explorerFolder"`
	PaneFolder     string `json:"paneFolder"`
	// DimFiles and DimWeb fade the file and browser panes the user is not
	// in, as DimUnfocused does the terminals; DimExplorer the Explorer.
	DimFiles    bool `json:"dimUnfocusedFiles"`
	DimWeb      bool `json:"dimUnfocusedWeb"`
	DimExplorer bool `json:"dimExplorer"`

	// Terminal
	FontFamily string  `json:"fontFamily"` // "" the font kero carries; "monospace" the system's
	FontSize   float32 `json:"fontSize"`
	LineHeight float32 `json:"lineHeight"`
	CellWidth  float32 `json:"cellWidth"`
	FontWeight int     `json:"fontWeight"`
	Ligatures  bool    `json:"ligatures"`
	// FontFeatures turn the font's OpenType features on and off, as
	// Ghostty's font-feature: "ss01", "-calt", "cv05=2". They apply
	// after Ligatures, so that they can turn one back on.
	FontFeatures []string `json:"fontFeatures,omitempty"`
	Thicken      bool     `json:"thicken"`
	MinContrast  float32  `json:"minContrast"`           // a WCAG ratio text keeps with its background
	DimUnfocused bool     `json:"dimUnfocusedTerminals"` // the terminals the user is not in fade
	PaddingColor string   `json:"paddingColor"`          // one of PaddingColors: what the padding around a terminal's text shows
	Cursor       string   `json:"cursor"`                // "block", "bar" or "underline"
	CursorBlink  bool     `json:"cursorBlink"`
	LightTheme   string   `json:"lightTheme"` // one of KeroThemes by its Name, or a Ghostty theme's
	DarkTheme    string   `json:"darkTheme"`
	OptionAsAlt  bool     `json:"optionAsAlt"`
	CopyOnSelect bool     `json:"copyOnSelect"`
	FontZoom     bool     `json:"fontZoom"`
	Clipboard    string   `json:"clipboard"`  // programs reading it: "ask", "allow" or "deny"
	RightClick   string   `json:"rightClick"` // "menu", "paste" or "copyOrPaste"
	// ScrollPrecision scales a touchpad's scrolling, and ScrollDiscrete is
	// the rows a notch of a mouse wheel scrolls, as Ghostty's
	// mouse-scroll-multiplier = precision:…,discrete:….
	ScrollPrecision float32 `json:"scrollPrecision"`
	ScrollDiscrete  float32 `json:"scrollDiscrete"`

	// Shell
	Shell      string   `json:"shell"` // "" the account's login shell
	Env        []string `json:"env"`   // "KEY=value", added to every pane's
	Scrollback int      `json:"scrollback"`

	// Notifications
	NotifyWaiting bool      `json:"notifyWaiting"` // a session needs you
	NotifyDone    bool      `json:"notifyDone"`    // an agent finished
	NotifyFailed  bool      `json:"notifyFailed"`  // a program reported it failed
	NotifySound   bool      `json:"notifySound"`
	DockBadge     DockBadge `json:"dockBadge"` // one of DockBadgeModes: what the badge counts
	BounceDock    bool      `json:"bounceDock"`
	// NotifyChildren notifies of orchestrators' children as of any other
	// session; off, their changes show in the sidebar alone, and only the
	// orchestrator's own notify, as it hears of its children itself.
	NotifyChildren bool `json:"notifyChildren"`

	// Agents
	RemoteControl bool `json:"remoteControl"` // kero focus and kero do drive the app
	// ResumeClaude, ResumeCodex, ResumePi, ResumeOpenCode and ResumeAgy
	// resume each agent's conversation, in the user's shell, as their
	// launchers and flags do: SessionPlaceholder in one is the
	// conversation's id. "" for the agent's own resume (Resume).
	ResumeClaude   string `json:"resumeClaude"`
	ResumeCodex    string `json:"resumeCodex"`
	ResumePi       string `json:"resumePi"`
	ResumeOpenCode string `json:"resumeOpenCode"`
	ResumeAgy      string `json:"resumeAgy"`
	// Agents are the commands a new agent session may start, in the
	// user's shell, as their aliases and flags have them: claude, cc,
	// codex --full-auto; DefaultAgent is the one the New Session dialog
	// has chosen as it opens.
	Agents       []string `json:"agents"`
	DefaultAgent string   `json:"defaultAgent"`
	// OrchestratorPrompt is an orchestrator's role prompt, its first
	// message: {goal} in it is its goal, {agent} DefaultAgent; "" for
	// Kero's own (orchestrator.DefaultPrompt). OrchestratorMaxChildren is
	// how many children an orchestrator may have running at once, 0 for
	// any number.
	OrchestratorPrompt      string `json:"orchestratorPrompt"`
	OrchestratorMaxChildren int    `json:"orchestratorMaxChildren"`
	// HeavySlots is how many builds and test runs agents may run at once,
	// over the whole machine: kero hook holds another until one ends, 0
	// for any number. HeavyCommands are the user's own, as heavy.Heavy
	// takes them. LowerAgentPriority runs agents' panes, and what they
	// start, at below normal priority (Windows).
	HeavySlots         int      `json:"heavySlots"`
	HeavyCommands      []string `json:"heavyCommands"`
	LowerAgentPriority bool     `json:"lowerAgentPriority"`
	// OrchestratorAgentArgs are arguments an orchestrator's agent gets
	// after its command, whichever agent it runs, as "--model opus";
	// AmaAgentArgs, Ama's. AmaPrompt is Ama's role prompt, which its
	// CLAUDE.md and AGENTS.md hold: "" for Kero's (ama.Instructions).
	OrchestratorAgentArgs string `json:"orchestratorAgentArgs"`
	AmaAgentArgs          string `json:"amaAgentArgs"`
	AmaPrompt             string `json:"amaPrompt"`
	// AmaAgent is the agent command Ama, the helper agent, runs: "" for
	// DefaultAgent's. AmaFontSize is its terminal's text, in points: 0 for
	// a point under FontSize, its window being smaller than the panes.
	// AmaHideStatusLine turns Claude Code's status line off in Ama's
	// folder, whose window has no room for it (internal/ama).
	AmaAgent          string  `json:"amaAgent"`
	AmaFontSize       float32 `json:"amaFontSize"`
	AmaHideStatusLine bool    `json:"amaHideStatusLine"`

	// Git
	GitStatus  bool   `json:"gitStatus"`  // each pane's branch and changes, which kerod follows
	DiffLayout string `json:"diffLayout"` // the changes panel's diffs: "auto", "unified" or "split"
	WrapLines  bool   `json:"wrapLines"`  // the viewer's diffs and files wrap long lines
	// CommitMessageCommand writes a commit message of what is staged,
	// given the prompt on its stdin, run in the user's shell; {session} in
	// it is the id of the pane's agent's conversation, to fork. "" for a
	// fork of that conversation, else a new run of Claude Code's or Codex's.
	CommitMessageCommand string `json:"commitMessageCommand"`
	// CommitMessagePrompt and PRMessagePrompt say how a commit message,
	// and a pull request's title and description, are written; "" for
	// kerod's own (commitmsg.DefaultCommitPrompt, DefaultPRPrompt).
	// ReviewPrompt is what the agent reviewing a pull request is asked,
	// "" for Kero's own. A repository's setup (Reviews) goes over each.
	CommitMessagePrompt string `json:"commitMessagePrompt"`
	PRMessagePrompt     string `json:"prMessagePrompt"`
	ReviewPrompt        string `json:"reviewPrompt"`
	// GuidePrompt is what the agent writing a pull request's review guide,
	// the tour of the Guide tab, is asked; "" for Kero's own.
	GuidePrompt string `json:"guidePrompt"`
	// Reviews are a repository's own setup, by its repository on GitHub
	// (OWNER/NAME, in lower case): how the Review view has an agent
	// review its pull requests, and how its messages are written.
	Reviews map[string]ReviewSetup `json:"reviews,omitempty"`
	// PRNotify is which new pull requests of the projects' repositories on
	// GitHub notify: "review", those the user's review is asked of; "all",
	// every one another opens; "off", none, which polls no more. They are
	// polled every PRPollMinutes.
	PRNotify      string `json:"prNotify"`
	PRPollMinutes int    `json:"prPollMinutes"`
	// PRWatchWake is what of a session's pull request wakes the agent in
	// the session: "all", its checks failing or passing, new comments and
	// reviews, and merge conflicts; "failures", its checks failing and
	// merge conflicts; "off", nothing, which watches it no more.
	PRWatchWake string `json:"prWatchWake"`
	// WorktreeBase is what a new branch the user names for a session's
	// own worktree starts from: "default", the repository's default
	// branch, or "current", the project folder's. WorktreeDir is where its
	// worktrees go, "" for .kero/worktrees in the repository.
	WorktreeBase string `json:"worktreeBase"`
	WorktreeDir  string `json:"worktreeDir"`

	// WorktreeFromOrigin fetches the remote's copy of a new worktree's
	// base branch, and starts the branch from that: from the local one
	// still when the fetch fails, as offline, or the local branch has
	// commits the remote's lacks.
	WorktreeFromOrigin bool `json:"worktreeFromOrigin"`

	// WorktreeBranchPrefix is what goes before a branch named from a new
	// worktree's task: "semantic", the kind of the work (feat/, fix/);
	// "static", WorktreeBranchStatic; "custom", what WorktreeBranchPrompt
	// says. WorktreeBranchPrompt is how the name is written, "" for
	// kerod's own (commitmsg.DefaultBranchPrompt).
	WorktreeBranchPrefix string `json:"worktreeBranchPrefix"`
	WorktreeBranchStatic string `json:"worktreeBranchStatic"`
	WorktreeBranchPrompt string `json:"worktreeBranchPrompt"`

	// WorktreeCleanup is when kerod removes the worktrees it made, at its
	// start and hourly; ProjectCleanup a project's own rules over it, by
	// the project's folder, one turned off keeping its worktrees.
	WorktreeCleanup WorktreeCleanup            `json:"worktreeCleanup"`
	ProjectCleanup  map[string]WorktreeCleanup `json:"projectCleanup,omitempty"`
	// BranchMaxWeeks hides from the branch switcher the branches with no
	// commit in that many weeks, unless its filter finds them; 0 hides
	// none.
	BranchMaxWeeks int `json:"branchMaxWeeks"`

	// Files
	Editor string `json:"editor"` // the command Open in Editor runs with a path; "" the app the system opens it with
	// HiddenFiles shows dotfiles in the Files view.
	HiddenFiles bool `json:"hiddenFiles"`
	// FileLightTheme and FileDarkTheme are the colors of code in editor
	// panes and the Explorer: "terminal" the terminals' theme, else a
	// theme as LightTheme names one.
	FileLightTheme string `json:"fileLightTheme"`
	FileDarkTheme  string `json:"fileDarkTheme"`

	// Browser
	BlockAds bool     `json:"blockAds"` // in browser panes, with AdLists
	AdLists  []string `json:"adLists"`  // the filter lists: adblock.Catalog's IDs, or URLs
	// DevTools opens a DevTools port on 127.0.0.1 that Playwright,
	// chrome-devtools-mcp and other tools drive the browser panes through,
	// on Windows, as Kero starts: the port DevToolsPort, or for 0, one
	// the browser picks.
	DevTools     bool `json:"devTools"`
	DevToolsPort int  `json:"devToolsPort"`

	// Keyboard: accelerators by action, over the defaults; "" unbinds.
	Shortcuts map[string]string `json:"shortcuts,omitempty"`

	// Hosts are other machines' kerods, which the app shows beside this
	// one's and the CLI reaches with -H.
	Hosts []Host `json:"hosts,omitempty"`
	// Listen are kerod's network listeners, for clients on other machines
	// (tailnet://:7373, tailnet-serve://), and ListenAllow who may connect
	// besides the machine's owner: tailnet logins, tag:name, or *.
	Listen      []string `json:"listen,omitempty"`
	ListenAllow []string `json:"listenAllow,omitempty"`
	// RemoteUpdates lets Kero on another machine that connects update the
	// app here to its version, and restart kerod into it, as it can a
	// server build: off unless the user turns it on here.
	RemoteUpdates bool `json:"remoteUpdates,omitempty"`
}

// Host is a machine whose kerod the app shows: its name, and its address
// (package remote).
type Host struct {
	Name string `json:"name"`
	Addr string `json:"addr"`
	// RemoteControl lets the host's programs drive the app, as kero focus
	// and kero do, which remote-control lets this machine's: off unless the
	// user trusts the host with it.
	RemoteControl bool `json:"remoteControl,omitempty"`
	// Color marks the host's sessions in the sidebar and its panes: one of
	// HostColors, "" for the one its name picks.
	Color string `json:"color,omitempty"`
}

// SessionPlaceholder is what a resume command has for the id of the
// conversation it resumes.
const SessionPlaceholder = "{session}"

// ResumeAgents are the agents whose conversations Kero resumes, in the
// order Settings shows their commands.
var ResumeAgents = []string{"claude", "codex", "pi", "opencode", "agy"}

// Resume returns the user's command that resumes an agent's
// conversations, nil for an agent with none to set.
func (s *Settings) Resume(agent string) *string {
	switch agent {
	case "claude":
		return &s.ResumeClaude
	case "codex":
		return &s.ResumeCodex
	case "pi":
		return &s.ResumePi
	case "opencode":
		return &s.ResumeOpenCode
	case "agy":
		return &s.ResumeAgy
	}
	return nil
}

// HostColors are the colors a host takes.
var HostColors = []string{"red", "orange", "amber", "green", "teal", "blue", "purple", "pink"}

// Host returns the host of a name, else nil.
func (s *Settings) Host(name string) *Host {
	for i := range s.Hosts {
		if strings.EqualFold(s.Hosts[i].Name, name) {
			return &s.Hosts[i]
		}
	}
	return nil
}

// Default returns the settings of a new install.
func Default() Settings {
	return Settings{
		NewSessionDir:   "current",
		SessionName:     proto.NameFocused,
		SidebarRows:     "detailed",
		SidebarCount:    true,
		ConfirmClose:    true,
		RestoreSessions: true,
		ResumeAgents:    true,
		QuitConfirm:     true,
		AppIcon:         "dock-and-menubar",
		KeepAwake:       "off",
		Appearance:      "system",
		Language:        "system",
		Vibrancy:        true,
		SessionsSide:    "left",
		ExplorerFolder:  "fit",
		PaneFolder:      "fit",
		DimUnfocused:    true,
		FontSize:        13,
		LineHeight:      1.22,
		CellWidth:       1,
		FontWeight:      400,
		Ligatures:       true,
		FontZoom:        true,
		MinContrast:     3,
		PaddingColor:    "extend",
		Cursor:          "block",
		CursorBlink:     true,
		LightTheme:      "paper",
		DarkTheme:       "paper",
		Clipboard:       "ask",
		RightClick:      "menu",
		ScrollPrecision: 1,
		ScrollDiscrete:  3,
		Scrollback:      4,
		NotifyWaiting:   true,
		NotifyDone:      true,
		NotifyFailed:    true,
		DockBadge:       DockBadgeWaiting,
		RemoteControl:   true,
		HeavySlots:      2,
		Agents:          []string{DefaultAgentCommand},
		DefaultAgent:    DefaultAgentCommand,
		GitStatus:       true,
		DiffLayout:      "auto",
		WorktreeBase:    "default",
		WorktreeCleanup: WorktreeCleanup{InactiveDays: 30, Merged: true},
		PRNotify:        "review",
		PRPollMinutes:   5,
		PRWatchWake:     "all",
		HiddenFiles:     true,
		FileLightTheme:  "terminal",
		FileDarkTheme:   "terminal",
		BlockAds:        true,
		AdLists:         slices.Clone(adblock.DefaultLists),
		DevToolsPort:    9222,

		WorktreeFromOrigin: true,

		// A new worktree's branch named from its task.
		WorktreeBranchPrefix: "semantic",
		WorktreeBranchStatic: "kero/",

		// Ama's window is small for Claude Code's status line.
		AmaHideStatusLine: true,

		// Agents' builds stay off the desktop's way.
		LowerAgentPriority: true,
	}
}

// DefaultAgentCommand is the agent a new agent session starts when the
// settings name none.
const DefaultAgentCommand = "claude"

// AgentCommands are the agents a new agent session may start, the default
// one among them, first when the list lacks it.
func (s *Settings) AgentCommands() []string {
	if slices.Contains(s.Agents, s.DefaultAgent) {
		return s.Agents
	}
	return append([]string{s.DefaultAgent}, s.Agents...)
}

// MinScrollMultiplier and MaxScrollMultiplier bound ScrollPrecision and
// ScrollDiscrete, as Ghostty bounds mouse-scroll-multiplier.
const (
	MinScrollMultiplier = 0.01
	MaxScrollMultiplier = 10000
)

// Languages are the languages the app is written in, as the catalogs of
// kero/locales name them.
var Languages = []string{"en", "ja", "zh-Hans"}

// AppIcons are where the app's icon shows on macOS: the Dock and the menu
// bar, the Dock alone, or the menu bar alone.
var AppIcons = []string{"dock-and-menubar", "dock", "menubar"}

// PaddingColors are what the padding around a terminal's text shows, as
// Ghostty's window-padding-color: the terminal's background; the colors
// of the cells beside it, but for a row a program left at the background;
// or theirs always.
var PaddingColors = []string{"background", "extend", "extend-always"}

// KeepAwakeModes are when Kero keeps the computer from sleeping: never,
// as long as it runs, or while an agent on this machine works.
var KeepAwakeModes = []string{"off", "on", "agents"}

// DockBadge is what the Dock's badge counts, one of DockBadgeModes.
type DockBadge string

// The modes of DockBadge (DockBadgeModes): the sessions that need you,
// those and the finished ones you haven't seen, or nothing.
const (
	DockBadgeWaiting       DockBadge = "waiting"
	DockBadgeWaitingUnread DockBadge = "waiting-and-unread"
	DockBadgeOff           DockBadge = "off"
)

// DockBadgeModes are what the Dock's badge counts: the sessions that need
// you, those and the finished ones you haven't seen yet, or nothing.
var DockBadgeModes = []DockBadge{DockBadgeWaiting, DockBadgeWaitingUnread, DockBadgeOff}

// UnmarshalJSON reads a mode, and the true and false the setting had
// before it took modes: what the JSON settings kero kept then held.
func (d *DockBadge) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) == nil {
		*d = DockBadge(s)
		return nil
	}
	var v bool
	if json.Unmarshal(b, &v) != nil {
		return fmt.Errorf("dockBadge is neither a mode nor true or false")
	}
	if v {
		*d = DockBadgeWaiting
	} else {
		*d = DockBadgeOff
	}
	return nil
}

// KeroThemes are kero's themes: the wash each shows under the window's
// cards, and its name in the configuration.
var KeroThemes = []struct{ ID, Name string }{
	{"rex", "petal"},
	{"mist", "mist"},
	{"meadow", "meadow"},
	{"dusk", "dusk"},
	{"tide", "tide"},
	{"apricot", "apricot"},
	{"aurora", "aurora"},
	{"dune", "dune"},
	{"paper", "paper"},
	{"plain", "plain"},
}

// Path returns the settings' file, the configuration (ConfigPath).
func Path() string { return ConfigPath() }

// legacyPath is where kero kept its settings before the configuration
// file, as JSON, which the first Load moves into it.
func legacyPath() string { return filepath.Join(proto.Dir(), "settings.json") }

var (
	mu       sync.Mutex
	cache    *Settings
	mtime    int64
	problems []string
)

// Load returns the settings, the defaults where the file says nothing.
// It reads the file again when it changed, so that a long-running reader,
// as kerod, sees the app's changes, and the user's.
func Load() Settings {
	mu.Lock()
	defer mu.Unlock()
	migrate()
	st, err := os.Stat(Path())
	if err != nil {
		cache, problems = nil, nil
		return Default()
	}
	if cache != nil && st.ModTime().UnixNano() == mtime {
		return clone(*cache)
	}
	b, err := os.ReadFile(Path())
	if err != nil {
		return Default()
	}
	s, probs := parse(string(b))
	cache, mtime, problems = &s, st.ModTime().UnixNano(), probs
	return clone(s)
}

// Problems returns what the file got wrong, as of the last Load: keys
// kero does not know, and values it cannot take, which keep their
// defaults.
func Problems() []string {
	mu.Lock()
	defer mu.Unlock()
	return slices.Clone(problems)
}

// migrate moves the settings of the JSON file kero kept before into the
// configuration, once; mu is held.
func migrate() {
	if _, err := os.Stat(Path()); err == nil {
		return
	}
	b, err := os.ReadFile(legacyPath())
	if err != nil {
		return
	}
	// Then, the themes were "kero" for background's.
	old := struct {
		Settings
		Background string `json:"background"`
	}{Settings: Default()}
	old.LightTheme, old.DarkTheme = "kero", "kero"
	if json.Unmarshal(b, &old) != nil {
		return
	}
	s := old.Settings
	if bg := keroThemeName(old.Background); bg != "" {
		s.LightTheme, s.DarkTheme = keroTheme(s.LightTheme, bg), keroTheme(s.DarkTheme, bg)
	}
	s.normalize()
	if write(s) == nil {
		os.Rename(legacyPath(), legacyPath()+".migrated")
	}
}

// Save writes the settings into the configuration, keeping what the user
// wrote around them (see format).
func Save(s Settings) error {
	mu.Lock()
	defer mu.Unlock()
	s.normalize()
	if err := write(s); err != nil {
		return err
	}
	c := clone(s)
	cache, problems = &c, nil
	if st, err := os.Stat(Path()); err == nil {
		mtime = st.ModTime().UnixNano()
	}
	return nil
}

// write writes the configuration; mu is held. A configuration that is a
// symlink, as one kept in a dotfiles repository is, stays one: the file it
// points to is what changes.
func write(s Settings) error {
	path := Target()
	old, _ := os.ReadFile(path)
	data := format(s, string(old))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	mode := os.FileMode(0o644)
	if st, err := os.Stat(path); err == nil {
		mode = st.Mode().Perm()
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(data), mode); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Target returns the file the configuration is in: Path, or the file it
// is a symlink to, as one kept in a dotfiles repository.
func Target() string { return target(Path()) }

// target returns the file a path's symlinks lead to, even one not there
// yet, else the path itself.
func target(path string) string {
	for range 40 {
		dest, err := os.Readlink(path)
		if err != nil {
			return path
		}
		if !filepath.IsAbs(dest) {
			dest = filepath.Join(filepath.Dir(path), dest)
		}
		path = dest
	}
	return path
}

// ReviewSetup is a repository's own setup: how an agent reviews its pull
// requests, Command starting the agent in a new session ("" for the shell
// alone), and Prompt what it is asked, its {placeholders} filled in for
// the pull request; and CommitPrompt and PRPrompt, how its commit
// messages and pull requests are written. An empty one is the setting's
// of all repositories. MergeMethod is how its pull requests merge by
// default: merge, squash or rebase, "" for the first GitHub allows of
// squash, merge and rebase.
type ReviewSetup struct {
	Command      string `json:"command,omitempty"`
	Prompt       string `json:"prompt,omitempty"`
	CommitPrompt string `json:"commitPrompt,omitempty"`
	PRPrompt     string `json:"prPrompt,omitempty"`
	MergeMethod  string `json:"mergeMethod,omitempty"`
}

// WorktreeCleanup is when kerod removes a worktree it made, which no
// session works in and which holds nothing of its own: no change, no
// untracked file, no ignored one but what can be made again. On, any of
// its rules removes one: no commit or checkout in it for InactiveDays
// (0 never), its pull request merged at the commit it's on, no commit
// of its own beyond the default branch, or no session left in it.
type WorktreeCleanup struct {
	On           bool `json:"on"`
	InactiveDays int  `json:"inactiveDays"`
	Merged       bool `json:"merged"`
	Unchanged    bool `json:"unchanged"`
	Closed       bool `json:"closed"`
}

// Removes reports whether the rules remove any worktree.
func (w WorktreeCleanup) Removes() bool {
	return w.On && (w.InactiveDays > 0 || w.Merged || w.Unchanged || w.Closed)
}

// CleanupFor returns the cleanup of the project in dir: its own, else
// WorktreeCleanup's.
func (s Settings) CleanupFor(dir string) WorktreeCleanup {
	if w, ok := s.ProjectCleanup[CleanupKey(dir)]; ok {
		return w
	}
	return s.WorktreeCleanup
}

// CleanupKey is a project's folder as ProjectCleanup has it.
func CleanupKey(dir string) string { return filepath.Clean(strings.TrimSpace(dir)) }

// cleanupRules writes a project's cleanup as worktree-cleanup-project has
// it: off, else on and its rules, as inactive:30,merged.
func cleanupRules(w WorktreeCleanup) string {
	if !w.On {
		return "off"
	}
	rules := []string{"on"}
	if w.InactiveDays > 0 {
		rules = append(rules, "inactive:"+strconv.Itoa(w.InactiveDays))
	}
	for _, r := range []struct {
		on   bool
		name string
	}{{w.Merged, "merged"}, {w.Unchanged, "unchanged"}, {w.Closed, "closed"}} {
		if r.on {
			rules = append(rules, r.name)
		}
	}
	return strings.Join(rules, ",")
}

// parseCleanupRules reads what cleanupRules writes; rules alone turn it
// on, without on.
func parseCleanupRules(text string) (WorktreeCleanup, error) {
	var w WorktreeCleanup
	for _, r := range strings.Split(text, ",") {
		r = strings.ToLower(strings.TrimSpace(r))
		name, value, _ := strings.Cut(r, ":")
		switch name {
		case "", "on":
		case "off":
			return WorktreeCleanup{}, nil
		case "inactive":
			n, err := strconv.Atoi(value)
			if err != nil || n < 0 {
				return w, fmt.Errorf("inactive:%s is no number of days", value)
			}
			w.InactiveDays = n
		case "merged":
			w.Merged = true
		case "unchanged":
			w.Unchanged = true
		case "closed":
			w.Closed = true
		default:
			return w, fmt.Errorf("%q is none of off, on, inactive:<days>, merged, unchanged, closed", r)
		}
	}
	w.On = true
	return w, nil
}

// Clone returns a copy that shares nothing with s.
func (s Settings) Clone() Settings { return clone(s) }

// ScrollbackBytes is a terminal's terminal.Options.Scrollback for the
// scrollback-limit, the same in kerod's copy of a pane and the app's: -1
// keeps none, as 0 would take the terminal's default.
func (s Settings) ScrollbackBytes() int {
	if s.Scrollback == 0 {
		return -1
	}
	return s.Scrollback << 20
}

func clone(s Settings) Settings {
	s.Env = append([]string(nil), s.Env...)
	s.FontFeatures = slices.Clone(s.FontFeatures)
	s.AdLists = slices.Clone(s.AdLists)
	s.Hosts = slices.Clone(s.Hosts)
	s.Listen = slices.Clone(s.Listen)
	s.ListenAllow = slices.Clone(s.ListenAllow)
	s.Agents = slices.Clone(s.Agents)
	if s.Shortcuts != nil {
		m := make(map[string]string, len(s.Shortcuts))
		for k, v := range s.Shortcuts {
			m[k] = v
		}
		s.Shortcuts = m
	}
	s.Reviews = maps.Clone(s.Reviews)
	s.ProjectCleanup = maps.Clone(s.ProjectCleanup)
	return s
}

// ParseFontFeatures reads OpenType features as font-feature takes them,
// as Ghostty's: tags of four characters, comma-separated, each turned on
// as ss01 or +ss01, off as -calt or calt=0, or set as cv05=2. It returns
// them as written, without spaces, or an error naming those it can't
// read; nil for none.
func ParseFontFeatures(list string) ([]string, error) {
	var out, bad []string
	for _, f := range strings.Split(list, ",") {
		f = strings.Join(strings.Fields(f), "")
		if f == "" {
			continue
		}
		if !validFeature(f) {
			bad = append(bad, strconv.Quote(f))
			continue
		}
		out = append(out, f)
	}
	if bad != nil {
		return out, fmt.Errorf("%s: write a tag of four characters, as ss01, -calt or cv05=2", strings.Join(bad, ", "))
	}
	return out, nil
}

func validFeature(f string) bool {
	tag, value, set := strings.Cut(f, "=")
	if rest, ok := strings.CutPrefix(tag, "-"); ok {
		if set {
			return false // -calt=1 says two things
		}
		tag = rest
	} else {
		tag = strings.TrimPrefix(tag, "+")
	}
	if set {
		if _, err := strconv.ParseUint(value, 10, 32); err != nil {
			return false
		}
	}
	return len(tag) == 4 && !strings.ContainsFunc(tag, func(r rune) bool { return r <= ' ' || r > '~' })
}

// normalize keeps values in range, as a file edited by hand may not.
func (s *Settings) normalize() {
	d := Default()
	oneOf := func(v *string, def string, ok ...string) {
		for _, o := range ok {
			if *v == o {
				return
			}
		}
		*v = def
	}
	oneOf(&s.NewSessionDir, d.NewSessionDir, "current", "project", "home", "custom")
	if s.NewSessionDir == "custom" && !IsFolderPath(s.NewSessionPath) {
		s.NewSessionDir = d.NewSessionDir
	}
	oneOf(&s.SidebarRows, d.SidebarRows, "detailed", "compact")
	oneOf(&s.Appearance, d.Appearance, "system", "light", "dark")
	oneOf(&s.Language, d.Language, append([]string{"system"}, Languages...)...)
	oneOf(&s.Cursor, d.Cursor, "block", "bar", "underline")
	oneOf(&s.Clipboard, d.Clipboard, "ask", "allow", "deny")
	oneOf(&s.RightClick, d.RightClick, "menu", "paste", "copyOrPaste")
	oneOf(&s.DiffLayout, d.DiffLayout, "auto", "unified", "split")
	s.BranchMaxWeeks = max(s.BranchMaxWeeks, 0)
	s.WorktreeCleanup.InactiveDays = max(s.WorktreeCleanup.InactiveDays, 0)
	for dir, w := range s.ProjectCleanup {
		w.InactiveDays = max(w.InactiveDays, 0)
		s.ProjectCleanup[dir] = w
	}
	oneOf(&s.WorktreeBase, d.WorktreeBase, "default", "current")
	oneOf(&s.WorktreeBranchPrefix, d.WorktreeBranchPrefix, "semantic", "static", "custom")
	if s.WorktreeBranchStatic = strings.TrimSpace(s.WorktreeBranchStatic); s.WorktreeBranchStatic == "" {
		s.WorktreeBranchStatic = d.WorktreeBranchStatic
	}
	var agents []string
	for _, cmd := range s.Agents {
		if cmd = strings.TrimSpace(cmd); cmd != "" && !slices.Contains(agents, cmd) {
			agents = append(agents, cmd)
		}
	}
	if agents == nil {
		agents = d.Agents
	}
	s.Agents = agents
	if s.DefaultAgent = strings.TrimSpace(s.DefaultAgent); s.DefaultAgent == "" {
		s.DefaultAgent = d.DefaultAgent
	}
	oneOf(&s.PRNotify, d.PRNotify, "review", "all", "off")
	if s.PRPollMinutes < 1 || s.PRPollMinutes > 1440 {
		s.PRPollMinutes = d.PRPollMinutes
	}
	if s.DevToolsPort < 0 || s.DevToolsPort > 65535 {
		s.DevToolsPort = d.DevToolsPort
	}
	oneOf(&s.PRWatchWake, d.PRWatchWake, "all", "failures", "off")
	oneOf(&s.AppIcon, d.AppIcon, AppIcons...)
	if !slices.Contains(DockBadgeModes, s.DockBadge) {
		s.DockBadge = d.DockBadge
	}
	oneOf(&s.SessionsSide, d.SessionsSide, "left", "right")
	oneOf(&s.ExplorerFolder, d.ExplorerFolder, "hidden", "folder", "full", "fit")
	oneOf(&s.PaneFolder, d.PaneFolder, "hidden", "folder", "full", "fit")
	if s.FontSize < 8 || s.FontSize > 36 {
		s.FontSize = d.FontSize
	}
	if s.AmaFontSize != 0 && (s.AmaFontSize < 8 || s.AmaFontSize > 36) {
		s.AmaFontSize = d.AmaFontSize
	}
	if s.LineHeight < 0.8 || s.LineHeight > 2.5 {
		s.LineHeight = d.LineHeight
	}
	if !(s.CellWidth >= 0.8 && s.CellWidth <= 2) {
		s.CellWidth = d.CellWidth
	}
	if s.FontWeight < 100 || s.FontWeight > 900 {
		s.FontWeight = d.FontWeight
	}
	if s.ScrollPrecision < MinScrollMultiplier || s.ScrollPrecision > MaxScrollMultiplier {
		s.ScrollPrecision = d.ScrollPrecision
	}
	if s.ScrollDiscrete < MinScrollMultiplier || s.ScrollDiscrete > MaxScrollMultiplier {
		s.ScrollDiscrete = d.ScrollDiscrete
	}
	if s.Scrollback < 0 || s.Scrollback > 256 {
		s.Scrollback = d.Scrollback
	}
	s.LightTheme, s.DarkTheme = keroTheme(s.LightTheme, d.LightTheme), keroTheme(s.DarkTheme, d.DarkTheme)
	for _, f := range []*string{&s.FileLightTheme, &s.FileDarkTheme} {
		switch *f {
		case "":
			*f = d.FileLightTheme
		case "kero":
			// kero's terminal colors, before kero's themes had names:
			// plain's now.
			*f = "plain"
		}
	}
}

// keroTheme is a theme as kero had it before theme took kero's themes by
// name: "kero" was the one background chose, bg, and "" none.
func keroTheme(theme, bg string) string {
	if theme == "" || theme == "kero" {
		return bg
	}
	return theme
}

// keroThemeName is the name of one of kero's themes as background, which
// theme followed before it took them by name, wrote it: "rex" in the JSON
// settings, else as theme does; "" for none.
func keroThemeName(bg string) string {
	for _, t := range KeroThemes {
		if bg == t.ID || bg == t.Name {
			return t.Name
		}
	}
	return ""
}

// ParseHost reads a host as the configuration's host key writes it:
// name=address, then its options: remote-control, color=<one of
// HostColors>.
func ParseHost(line string) (Host, error) {
	name, rest, ok := strings.Cut(strings.TrimSpace(line), "=")
	name = strings.TrimSpace(name)
	fields := strings.Fields(rest)
	if !ok || len(fields) == 0 {
		return Host{}, fmt.Errorf("%q is not name=address", line)
	}
	if !remote.ValidName(name) {
		return Host{}, fmt.Errorf("%q can't name a host: use letters, digits, dots and dashes (and not local)", name)
	}
	a, err := remote.ParseAddr(fields[0])
	if err != nil {
		return Host{}, err
	}
	h := Host{Name: name, Addr: a.String()}
	for _, o := range fields[1:] {
		switch k, v, _ := strings.Cut(o, "="); {
		case o == "remote-control":
			h.RemoteControl = true
		case k == "color" && slices.Contains(HostColors, v):
			h.Color = v
		case k == "color":
			return Host{}, fmt.Errorf("%s: no color %q (%s)", name, v, strings.Join(HostColors, ", "))
		default:
			return Host{}, fmt.Errorf("%s: no option %q (remote-control, color=…)", name, o)
		}
	}
	return h, nil
}
