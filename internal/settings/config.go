package settings

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"kero/internal/actions"
	"kero/internal/adblock"
	"kero/internal/proto"
	"kero/internal/remote"
)

// kero's configuration is a file of lines `key = value`, as Ghostty's:
// `#` starts a comment, and keys that hold lists, as env and keybind,
// repeat. The keys are Ghostty's where they mean what Ghostty's do. A
// file holds what the user changed; the rest is the defaults. The
// Settings window edits it in place, keeping its comments and order.

// ConfigPath returns the configuration file: $KERO_CONFIG, else
// $XDG_CONFIG_HOME/kero/config, else ~/.config/kero/config; kero-dev in
// place of kero for a development build (proto.Name).
func ConfigPath() string {
	if p := os.Getenv("KERO_CONFIG"); p != "" {
		return p
	}
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		home, _ := os.UserHomeDir()
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, proto.Name(), "config")
}

// AgentsPath returns the user's agents file, agents.toml, beside the
// configuration file: the rules that tell what an agent is doing from its
// screen (package detect), which the flat configuration can't hold.
func AgentsPath() string {
	return filepath.Join(filepath.Dir(ConfigPath()), "agents.toml")
}

// key is a key of the configuration: how it reads and writes a setting.
type key struct {
	name string
	doc  string
	list bool // repeats, one value a line
	// text, a value of lines, which the file holds on one line (escapeText);
	// repo, a line a GitHub repository, <owner>/<name>=<value>.
	text, repo bool
	get        func(*Settings) []string
	set  func(*Settings, []string) error
}

func boolKey(name, doc string, f func(*Settings) *bool) key {
	return key{name: name, doc: doc,
		get: func(s *Settings) []string { return []string{strconv.FormatBool(*f(s))} },
		set: func(s *Settings, v []string) error {
			b, err := strconv.ParseBool(v[len(v)-1])
			if err != nil {
				return fmt.Errorf("%q is not true or false", v[len(v)-1])
			}
			*f(s) = b
			return nil
		}}
}

func choiceKey(name, doc string, f func(*Settings) *string, choices ...string) key {
	return key{name: name, doc: doc + " (" + strings.Join(choices, ", ") + ")",
		get: func(s *Settings) []string { return []string{*f(s)} },
		set: func(s *Settings, v []string) error {
			c := v[len(v)-1]
			if !slices.Contains(choices, c) {
				return fmt.Errorf("%q is none of %s", c, strings.Join(choices, ", "))
			}
			*f(s) = c
			return nil
		}}
}

func stringKey(name, doc string, f func(*Settings) *string) key {
	return key{name: name, doc: doc,
		get: func(s *Settings) []string { return []string{*f(s)} },
		set: func(s *Settings, v []string) error { *f(s) = v[len(v)-1]; return nil }}
}

// textKey is a string of lines, which the file holds on one line, as
// escapeText writes it.
func textKey(name, doc string, f func(*Settings) *string) key {
	return key{name: name, doc: doc, text: true,
		get: func(s *Settings) []string { return []string{escapeText(*f(s))} },
		set: func(s *Settings, v []string) error { *f(s) = unescapeText(v[len(v)-1]); return nil }}
}

// reviewKey is a field of Settings.Reviews, one line a repository:
// <owner>/<name>=<value>, the value as escapeText writes it. The keys of
// the setup's other fields leave them as they are.
func reviewKey(name, doc string, f func(*ReviewSetup) *string) key {
	return key{name: name, doc: doc, list: true, text: true, repo: true,
		get: func(s *Settings) []string {
			var out []string
			for _, repo := range slices.Sorted(maps.Keys(s.Reviews)) {
				r := s.Reviews[repo]
				if v := *f(&r); v != "" {
					out = append(out, repo+"="+escapeText(v))
				}
			}
			return out
		},
		set: func(s *Settings, v []string) error {
			for repo, r := range s.Reviews {
				*f(&r) = ""
				s.Reviews[repo] = r
			}
			var bad []string
			for _, line := range v {
				repo, value, ok := strings.Cut(line, "=")
				repo = strings.ToLower(strings.TrimSpace(repo))
				if !ok || !strings.Contains(repo, "/") {
					if strings.TrimSpace(line) != "" {
						bad = append(bad, fmt.Sprintf("%q is not <owner>/<name>=<value>", line))
					}
					continue
				}
				if s.Reviews == nil {
					s.Reviews = map[string]ReviewSetup{}
				}
				r := s.Reviews[repo]
				*f(&r) = unescapeText(strings.TrimSpace(value))
				s.Reviews[repo] = r
			}
			if bad != nil {
				return fmt.Errorf("%s", strings.Join(bad, "; "))
			}
			return nil
		}}
}

// escapeText writes text on one line, as a value the file keeps as it is:
// its newlines as \n, its quotes and backslashes escaped with a
// backslash, and # as \x23, as a # would have format quote the value,
// which parse doesn't take the escapes out of.
func escapeText(text string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n")) {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
		case '"':
			b.WriteString(`\"`)
		case '#':
			b.WriteString(`\x23`)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// unescapeText reads what escapeText wrote; a backslash before anything
// else stays, as a hand-written path's does.
func unescapeText(v string) string {
	var b strings.Builder
	for i := 0; i < len(v); i++ {
		if v[i] != '\\' || i+1 == len(v) {
			b.WriteByte(v[i])
			continue
		}
		switch {
		case v[i+1] == 'n':
			b.WriteByte('\n')
		case v[i+1] == '\\' || v[i+1] == '"':
			b.WriteByte(v[i+1])
		case strings.HasPrefix(v[i+1:], "x23"):
			b.WriteByte('#')
			i += 2
		default:
			b.WriteByte('\\')
			continue
		}
		i++
	}
	return b.String()
}

func numberKey(name, doc string, get func(*Settings) float64, set func(*Settings, float64)) key {
	return key{name: name, doc: doc,
		get: func(s *Settings) []string { return []string{strconv.FormatFloat(get(s), 'f', -1, 64)} },
		set: func(s *Settings, v []string) error {
			n, err := strconv.ParseFloat(v[len(v)-1], 64)
			if err != nil {
				return fmt.Errorf("%q is not a number", v[len(v)-1])
			}
			set(s, n)
			return nil
		}}
}

// themeKey is a theme for light windows and one for dark, which f returns:
// one name for both, or light:<theme>,dark:<theme>.
func themeKey(name, doc string, f func(*Settings) (light, dark *string)) key {
	return key{name: name, doc: doc,
		get: func(s *Settings) []string {
			light, dark := f(s)
			if *light == *dark {
				return []string{*light}
			}
			return []string{"light:" + *light + ",dark:" + *dark}
		},
		set: func(s *Settings, v []string) error {
			light, dark := f(s)
			val := v[len(v)-1]
			if !strings.Contains(val, ":") {
				*light, *dark = val, val
				return nil
			}
			for _, part := range strings.Split(val, ",") {
				k, t, ok := strings.Cut(strings.TrimSpace(part), ":")
				switch {
				case ok && k == "light":
					*light = strings.TrimSpace(t)
				case ok && k == "dark":
					*dark = strings.TrimSpace(t)
				default:
					return fmt.Errorf("%q: write light:<theme>,dark:<theme>", val)
				}
			}
			return nil
		}}
}

// mapChoice maps the values of a choice in the file to those of Settings.
func mapChoice(name, doc string, f func(*Settings) *string, file, ours []string) key {
	return key{name: name, doc: doc + " (" + strings.Join(file, ", ") + ")",
		get: func(s *Settings) []string { return []string{file[max(slices.Index(ours, *f(s)), 0)]} },
		set: func(s *Settings, v []string) error {
			i := slices.Index(file, v[len(v)-1])
			if i < 0 {
				return fmt.Errorf("%q is none of %s", v[len(v)-1], strings.Join(file, ", "))
			}
			*f(s) = ours[i]
			return nil
		}}
}

// dockBadgeKey reads what the Dock's badge counts, and the true and false
// the key had before it took modes: the number of sessions that need you,
// and nothing.
var dockBadgeKey = key{name: "dock-badge",
	doc: "what the Dock's badge counts: the sessions that need you, those and the finished ones you haven't seen, or nothing (waiting, waiting-and-unread, off)",
	get: func(s *Settings) []string { return []string{string(s.DockBadge)} },
	set: func(s *Settings, v []string) error {
		switch c := v[len(v)-1]; c {
		case "waiting":
			s.DockBadge = DockBadgeWaiting
		case "waiting-and-unread":
			s.DockBadge = DockBadgeWaitingUnread
		case "off":
			s.DockBadge = DockBadgeOff
		default:
			b, err := strconv.ParseBool(c)
			if err != nil {
				return fmt.Errorf("%q is none of waiting, waiting-and-unread, off", c)
			}
			if b {
				s.DockBadge = DockBadgeWaiting
			} else {
				s.DockBadge = DockBadgeOff
			}
		}
		return nil
	}}

// newSessionDirKey takes a folder of the user's too, as ~/… or an
// absolute path, besides the choices.
var newSessionDirKey = key{name: "new-session-directory",
	doc: "where a new session starts (current, project, home, or a folder such as ~/Developer, home when it is gone; sessions on other hosts start in their home)",
	get: func(s *Settings) []string {
		if s.NewSessionDir == "custom" {
			return []string{s.NewSessionPath}
		}
		return []string{s.NewSessionDir}
	},
	set: func(s *Settings, v []string) error {
		c := v[len(v)-1]
		switch {
		case slices.Contains([]string{"current", "project", "home"}, c):
			s.NewSessionDir = c
		case IsFolderPath(c):
			s.NewSessionDir, s.NewSessionPath = "custom", c
		default:
			return fmt.Errorf("%q is none of current, project, home, nor a folder as ~/… or an absolute path", c)
		}
		return nil
	}}

// IsFolderPath tells a folder new-session-directory can name: ~/… or
// absolute.
func IsFolderPath(p string) bool {
	return p == "~" || strings.HasPrefix(p, "~/") || runtime.GOOS == "windows" && strings.HasPrefix(p, `~\`) || filepath.IsAbs(p)
}

// keys are the configuration's keys, in the order a new file and
// `kero config show` list them.
var keys = []key{
	newSessionDirKey,
	choiceKey("session-name", "what names a session you or an agent didn't: the program in the pane you're in, else in the one that most needs you; the program in the one that most needs you; or the first pane's folder",
		func(s *Settings) *string { return &s.SessionName }, proto.NameFocused, proto.NameLead, proto.NameFolder),
	choiceKey("sidebar-rows", "how the sidebar shows a session: detailed, with its status message, else its branch and changes, on a second line; or compact, on one line",
		func(s *Settings) *string { return &s.SidebarRows }, "detailed", "compact"),
	boolKey("sidebar-session-count", "show, beside a project's name in the sidebar, how many sessions it holds", func(s *Settings) *bool { return &s.SidebarCount }),
	boolKey("focus-follows-mouse", "focus the pane the pointer moves into", func(s *Settings) *bool { return &s.FocusFollowsMouse }),
	boolKey("confirm-close", "ask before closing a pane a program runs in", func(s *Settings) *bool { return &s.ConfirmClose }),
	boolKey("restore-sessions", "start sessions again after kerod restarts, as after a reboot", func(s *Settings) *bool { return &s.RestoreSessions }),
	boolKey("resume-agents", "as sessions start again, resume the conversation of the coding agent each pane ran", func(s *Settings) *bool { return &s.ResumeAgents }),
	boolKey("session-history", "list the coding agents' ended conversations in the sidebar, to resume or archive", func(s *Settings) *bool { return &s.SessionHistory }),
	choiceKey("macos-show-app-icon", "where Kero's icon shows; closing the window keeps Kero running in the menu bar while it shows there. Windows and Linux always show it in the notification area",
		func(s *Settings) *string { return &s.AppIcon }, AppIcons...),
	choiceKey("keep-computer-awake", "keep this computer from sleeping: never; as long as Kero runs; or while an agent on it works. Closing a Mac's lid still sleeps it",
		func(s *Settings) *string { return &s.KeepAwake }, KeepAwakeModes...),

	choiceKey("window-theme", "the app's appearance", func(s *Settings) *string { return &s.Appearance }, "system", "light", "dark"),
	choiceKey("language", "the app's language; system follows the system's", func(s *Settings) *string { return &s.Language }, append([]string{"system"}, Languages...)...),
	boolKey("window-translucent", "let the desktop show through the window", func(s *Settings) *bool { return &s.Vibrancy }),
	stringKey("app-font", "the font of the app's own text, not the terminals': empty for the system's; Kero carries Inter, Geist, Mona Sans, Public Sans, IBM Plex Sans, Plus Jakarta Sans, Manrope, Figtree, DM Serif Display and Playfair Display", func(s *Settings) *string { return &s.AppFont }),
	choiceKey("sessions-sidebar", "the side of the window the sessions' sidebar takes; the right sidebar and the viewer take the other", func(s *Settings) *string { return &s.SessionsSide }, "left", "right"),
	choiceKey("explorer-folder", "what the viewer's header shows of its folder: nothing, its name, its path, or the most of those that fits", func(s *Settings) *string { return &s.ExplorerFolder }, "hidden", "folder", "full", "fit"),
	boolKey("dim-unfocused-files", "fade the file panes you're not in, when a session has several panes", func(s *Settings) *bool { return &s.DimFiles }),
	boolKey("dim-unfocused-web", "fade the browser panes you're not in, when a session has several panes", func(s *Settings) *bool { return &s.DimWeb }),
	boolKey("dim-unfocused-explorer", "fade the viewer while you're not in it", func(s *Settings) *bool { return &s.DimExplorer }),
	choiceKey("pane-folder", "what a pane's header shows of its folder: nothing, its name, its path, or the most of those that fits", func(s *Settings) *string { return &s.PaneFolder }, "hidden", "folder", "full", "fit"),

	stringKey("font-family", "the terminals' font: empty for JetBrains Mono Nerd Font, which Kero carries; monospace for the system's", func(s *Settings) *string { return &s.FontFamily }),
	numberKey("font-size", "in points", func(s *Settings) float64 { return float64(s.FontSize) }, func(s *Settings, n float64) { s.FontSize = float32(n) }),
	numberKey("font-weight", "100 to 900", func(s *Settings) float64 { return float64(s.FontWeight) }, func(s *Settings, n float64) { s.FontWeight = int(n) }),
	numberKey("line-height", "a multiple of the font's", func(s *Settings) float64 { return float64(s.LineHeight) }, func(s *Settings, n float64) { s.LineHeight = float32(n) }),
	numberKey("cell-width", "the width of terminal cells, a multiple of the font's, from 0.8 to 2; the text keeps its size", func(s *Settings) float64 { return float64(s.CellWidth) }, func(s *Settings, n float64) { s.CellWidth = float32(n) }),
	boolKey("font-ligatures", "join characters as the font draws them", func(s *Settings) *bool { return &s.Ligatures }),
	{name: "font-feature", doc: "the font's OpenType features, as Ghostty's: ss01 turns one on, -calt turns one off, cv05=2 picks an alternate; comma-separated or repeated, and applied after font-ligatures", list: true,
		get: func(s *Settings) []string { return slices.Clone(s.FontFeatures) },
		set: func(s *Settings, v []string) error {
			s.FontFeatures = nil
			var bad []string
			for _, l := range v {
				if strings.TrimSpace(l) == "" {
					s.FontFeatures = nil // an empty value clears those before it
					continue
				}
				fs, err := ParseFontFeatures(l)
				s.FontFeatures = append(s.FontFeatures, fs...)
				if err != nil {
					bad = append(bad, err.Error())
				}
			}
			if bad != nil {
				return fmt.Errorf("%s", strings.Join(bad, "; "))
			}
			return nil
		}},
	boolKey("font-thicken", "a heavier stroke, as Ghostty's", func(s *Settings) *bool { return &s.Thicken }),
	numberKey("minimum-contrast", "the least contrast text keeps with its background, 1 (none) to 21, as Ghostty's", func(s *Settings) float64 { return float64(s.MinContrast) }, func(s *Settings, n float64) { s.MinContrast = float32(min(max(n, 1), 21)) }),
	choiceKey("window-padding-color", "what the padding around a terminal's text shows: the background, or the colors of the cells beside it, as Ghostty's",
		func(s *Settings) *string { return &s.PaddingColor }, PaddingColors...),
	boolKey("dim-unfocused-terminals", "fade the terminals you're not in, when a session has several panes", func(s *Settings) *bool { return &s.DimUnfocused }),
	themeKey("theme", "the theme of the window, its panes and terminals: one of kero's ("+strings.Join(keroThemeNames(), ", ")+"), a Ghostty theme, or light:<theme>,dark:<theme>",
		func(s *Settings) (*string, *string) { return &s.LightTheme, &s.DarkTheme }),
	themeKey("file-theme", "the colors of code in editor panes and the viewer: terminal for the terminals' theme, else as theme",
		func(s *Settings) (*string, *string) { return &s.FileLightTheme, &s.FileDarkTheme }),
	choiceKey("cursor-style", "programs may change it", func(s *Settings) *string { return &s.Cursor }, "block", "bar", "underline"),
	boolKey("cursor-style-blink", "", func(s *Settings) *bool { return &s.CursorBlink }),
	boolKey("macos-option-as-alt", "Option sends Alt (Meta) to programs", func(s *Settings) *bool { return &s.OptionAsAlt }),
	boolKey("copy-on-select", "what you select goes to the clipboard", func(s *Settings) *bool { return &s.CopyOnSelect }),
	boolKey("font-zoom", "the wheel with Command (Control elsewhere) held and the Bigger and Smaller shortcuts change the font size", func(s *Settings) *bool { return &s.FontZoom }),
	choiceKey("clipboard-read", "programs reading the clipboard (OSC 52)", func(s *Settings) *string { return &s.Clipboard }, "ask", "allow", "deny"),
	mapChoice("right-click-action", "", func(s *Settings) *string { return &s.RightClick },
		[]string{"context-menu", "paste", "copy-or-paste"}, []string{"menu", "paste", "copyOrPaste"}),

	{name: "mouse-scroll-multiplier", doc: "how far scrolling goes, as Ghostty's: precision:<n> scales a touchpad's, discrete:<n> is the rows a notch of a mouse wheel scrolls; both comma-separated, or one number for both",
		get: func(s *Settings) []string {
			f := func(n float32) string { return strconv.FormatFloat(float64(n), 'f', -1, 32) }
			return []string{"precision:" + f(s.ScrollPrecision) + ",discrete:" + f(s.ScrollDiscrete)}
		},
		set: func(s *Settings, v []string) error {
			val := v[len(v)-1]
			n := func(t string) (float32, error) {
				f, err := strconv.ParseFloat(strings.TrimSpace(t), 32)
				if err != nil {
					return 0, fmt.Errorf("%q is not a number", strings.TrimSpace(t))
				}
				return float32(min(max(f, MinScrollMultiplier), MaxScrollMultiplier)), nil
			}
			if !strings.Contains(val, ":") {
				f, err := n(val)
				if err != nil {
					return err
				}
				s.ScrollPrecision, s.ScrollDiscrete = f, f
				return nil
			}
			for _, part := range strings.Split(val, ",") {
				k, t, _ := strings.Cut(strings.TrimSpace(part), ":")
				var dst *float32
				switch k {
				case "precision":
					dst = &s.ScrollPrecision
				case "discrete":
					dst = &s.ScrollDiscrete
				default:
					return fmt.Errorf("%q: write precision:<n>,discrete:<n>", val)
				}
				f, err := n(t)
				if err != nil {
					return err
				}
				*dst = f
			}
			return nil
		}},

	stringKey("command", "the shell of new panes: empty for your login shell", func(s *Settings) *string { return &s.Shell }),
	{name: "env", doc: "added to every pane's environment, as NAME=value; repeat it", list: true,
		get: func(s *Settings) []string { return slices.Clone(s.Env) },
		set: func(s *Settings, v []string) error {
			s.Env = nil
			for _, kv := range v {
				if !strings.Contains(kv, "=") {
					return fmt.Errorf("%q is not NAME=value", kv)
				}
				s.Env = append(s.Env, kv)
			}
			return nil
		}},
	numberKey("scrollback-limit", "the output each pane keeps, in megabytes; 0 for none", func(s *Settings) float64 { return float64(s.Scrollback) }, func(s *Settings, n float64) { s.Scrollback = int(n) }),

	boolKey("notify-on-waiting", "when a session needs you", func(s *Settings) *bool { return &s.NotifyWaiting }),
	boolKey("notify-on-done", "when an agent finishes", func(s *Settings) *bool { return &s.NotifyDone }),
	boolKey("notify-on-error", "when a program reports it failed", func(s *Settings) *bool { return &s.NotifyFailed }),
	boolKey("notify-sound", "", func(s *Settings) *bool { return &s.NotifySound }),
	dockBadgeKey,
	boolKey("dock-bounce", "once, when a session comes to need you", func(s *Settings) *bool { return &s.BounceDock }),
	boolKey("notify-children", "notify of an orchestrator's child sessions too, as of any other session: off, only the orchestrator's own waiting and errors notify, and its children's show in the sidebar", func(s *Settings) *bool { return &s.NotifyChildren }),

	boolKey("remote-control", "kero do, kero focus and kero browser drive the app", func(s *Settings) *bool { return &s.RemoteControl }),
	{name: "agent", doc: "a command a new agent session may start, run in your shell, as claude, cc or codex --full-auto; repeat it", list: true,
		get: func(s *Settings) []string { return slices.Clone(s.Agents) },
		set: func(s *Settings, v []string) error {
			s.Agents = nil
			for _, cmd := range v {
				if cmd = strings.TrimSpace(cmd); cmd != "" {
					s.Agents = append(s.Agents, cmd)
				}
			}
			return nil
		}},
	stringKey("default-agent", "the agent command the New Session dialog has chosen as it opens", func(s *Settings) *string { return &s.DefaultAgent }),
	textKey("orchestrator-prompt", "an orchestrator's role prompt, the first message its agent gets, with \\n between lines; {goal} in it is the orchestrator's goal and {agent} default-agent; empty for Kero's", func(s *Settings) *string { return &s.OrchestratorPrompt }),
	numberKey("orchestrator-max-children", "how many child sessions an orchestrator may have running at once: kero new refuses another; 0 for any number", func(s *Settings) float64 { return float64(s.OrchestratorMaxChildren) }, func(s *Settings, n float64) { s.OrchestratorMaxChildren = max(0, int(n)) }),
	numberKey("heavy-slots", "how many builds and test runs agents may run at once, over the whole machine: Kero holds another, before it starts, until one ends; 0 for any number", func(s *Settings) float64 { return float64(s.HeavySlots) }, func(s *Settings, n float64) { s.HeavySlots = max(0, int(n)) }),
	{name: "heavy-command", doc: "a command that counts as a build or test run for heavy-slots, as its start: just build; one after a ! never counts, as !make help; repeat it", list: true,
		get: func(s *Settings) []string { return slices.Clone(s.HeavyCommands) },
		set: func(s *Settings, v []string) error {
			s.HeavyCommands = nil
			for _, cmd := range v {
				if cmd = strings.TrimSpace(cmd); cmd != "" && cmd != "!" {
					s.HeavyCommands = append(s.HeavyCommands, cmd)
				}
			}
			return nil
		}},
	boolKey("lower-agent-priority", "run agents, and what they start, at below normal priority, so that your desktop stays quick while they build (Windows)", func(s *Settings) *bool { return &s.LowerAgentPriority }),
	stringKey("orchestrator-agent-args", "arguments an orchestrator's agent gets after its command, whichever agent it is, as --model opus, as the shell reads them; when it resumes too", func(s *Settings) *string { return &s.OrchestratorAgentArgs }),
	stringKey("ama-agent", "the agent command Ama, the helper agent, runs; empty for default-agent's", func(s *Settings) *string { return &s.AmaAgent }),
	stringKey("ama-agent-args", "arguments Ama's agent gets after its command, whichever agent it is, as --model sonnet, as the shell reads them; when it resumes too", func(s *Settings) *string { return &s.AmaAgentArgs }),
	textKey("ama-prompt", "Ama's role prompt, which Kero writes into its folder's CLAUDE.md and AGENTS.md, with \\n between lines; empty for Kero's", func(s *Settings) *string { return &s.AmaPrompt }),
	numberKey("ama-font-size", "the size of the text of Ama's terminal, in points; 0 for a point under font-size", func(s *Settings) float64 { return float64(s.AmaFontSize) }, func(s *Settings, n float64) { s.AmaFontSize = float32(n) }),
	boolKey("ama-hide-status-line", "turn Claude Code's status line off for Ama alone, in the .claude/settings.json of Ama's folder; your own Claude Code settings stay as they are", func(s *Settings) *bool { return &s.AmaHideStatusLine }),
	stringKey("resume-command-claude", "the command that resumes a Claude Code conversation, run in your shell, as cc --yolo --resume {session}; {session} in it is the conversation's id: empty for claude --resume {session}", func(s *Settings) *string { return &s.ResumeClaude }),
	stringKey("resume-command-codex", "the command that resumes a Codex conversation, as resume-command-claude: empty for codex resume {session}", func(s *Settings) *string { return &s.ResumeCodex }),
	stringKey("resume-command-pi", "the command that resumes a Pi conversation, as resume-command-claude: empty for pi --session {session}", func(s *Settings) *string { return &s.ResumePi }),
	stringKey("resume-command-opencode", "the command that resumes an OpenCode conversation, as resume-command-claude: empty for opencode --session {session}", func(s *Settings) *string { return &s.ResumeOpenCode }),
	stringKey("resume-command-agy", "the command that resumes an Antigravity CLI conversation, as resume-command-claude: empty for agy --conversation {session}", func(s *Settings) *string { return &s.ResumeAgy }),
	{name: "host", doc: "another machine whose sessions the app shows, as name=address: [user@]host or ssh://… over SSH, wsl://distro, http(s)://… for kerod's tailnet listener; add remote-control after it to let its programs drive the app, and color=red, orange, amber, green, teal, blue, purple or pink to mark its sessions; repeat it", list: true,
		get: func(s *Settings) []string {
			var out []string
			for _, h := range s.Hosts {
				v := h.Name + "=" + h.Addr
				if h.RemoteControl {
					v += " remote-control"
				}
				if h.Color != "" {
					v += " color=" + h.Color
				}
				out = append(out, v)
			}
			return out
		},
		set: func(s *Settings, v []string) error {
			s.Hosts = nil
			var bad []string
			for _, line := range v {
				h, err := ParseHost(line)
				if err == nil && s.Host(h.Name) != nil {
					err = fmt.Errorf("%q is named twice", h.Name)
				}
				if err != nil {
					bad = append(bad, err.Error())
					continue
				}
				s.Hosts = append(s.Hosts, h)
			}
			if bad != nil {
				return fmt.Errorf("%s", strings.Join(bad, "; "))
			}
			return nil
		}},
	{name: "listen", doc: "let Kero on other machines reach this one's sessions: tailnet://:7373 on its Tailscale addresses, tailnet-serve:// for Tailscale Serve; repeat it", list: true,
		get: func(s *Settings) []string { return slices.Clone(s.Listen) },
		set: func(s *Settings, v []string) error {
			s.Listen = nil
			var bad []string
			for _, l := range v {
				if _, err := remote.ParseListen(l); err != nil {
					bad = append(bad, err.Error())
					continue
				}
				s.Listen = append(s.Listen, strings.TrimSpace(l))
			}
			if bad != nil {
				return fmt.Errorf("%s", strings.Join(bad, "; "))
			}
			return nil
		}},
	{name: "listen-allow", doc: "who besides this machine's owner may connect to a listener: a tailnet login, tag:name, or * for anyone on the tailnet; repeat it", list: true,
		get: func(s *Settings) []string { return slices.Clone(s.ListenAllow) },
		set: func(s *Settings, v []string) error {
			s.ListenAllow = nil
			for _, a := range v {
				if a = strings.TrimSpace(a); a != "" {
					s.ListenAllow = append(s.ListenAllow, a)
				}
			}
			return nil
		}},
	boolKey("remote-updates", "let Kero on another machine that connects update the Kero app here to its version, which restarts it", func(s *Settings) *bool { return &s.RemoteUpdates }),
	boolKey("git-status", "show the git branch and changes of each session", func(s *Settings) *bool { return &s.GitStatus }),
	numberKey("branch-max-age", "hide from the branch switcher the branches with no commit in that many weeks, unless its filter finds them; 0 for none", func(s *Settings) float64 { return float64(s.BranchMaxWeeks) }, func(s *Settings, n float64) { s.BranchMaxWeeks = int(n) }),
	choiceKey("worktree-base", "what a new branch you name for a session's own git worktree starts from: the repository's default branch, or the branch of the project's folder", func(s *Settings) *string { return &s.WorktreeBase }, "default", "current"),
	boolKey("worktree-from-origin", "fetch the remote's copy of a new worktree's base branch and start the branch from it; from the local branch when the fetch fails, as offline, or the local branch has commits the remote's lacks", func(s *Settings) *bool { return &s.WorktreeFromOrigin }),
	stringKey("worktree-dir", "where sessions' own git worktrees go, each under its repository's name; empty for .kero/worktrees in the repository", func(s *Settings) *string { return &s.WorktreeDir }),
	choiceKey("worktree-branch-prefix", "what goes before a branch Kero names from a new worktree's task: the kind of the work, as feat/ or fix/; worktree-branch-static-prefix; or what worktree-branch-prompt says", func(s *Settings) *string { return &s.WorktreeBranchPrefix }, "semantic", "static", "custom"),
	stringKey("worktree-branch-static-prefix", "the prefix of a named branch while worktree-branch-prefix is static, as kero/; {type} in it is the kind of the work", func(s *Settings) *string { return &s.WorktreeBranchStatic }),
	textKey("worktree-branch-prompt", "how a new worktree's branch is named from its task, over Kero's own, with \\n between lines; empty for Kero's", func(s *Settings) *string { return &s.WorktreeBranchPrompt }),
	boolKey("worktree-cleanup-enabled", "remove the worktrees Kero made, as Kero starts and hourly, once a rule of worktree-cleanup-* says so; never one a session works in, or one with changes, untracked files or ignored files that can't be made again", func(s *Settings) *bool { return &s.WorktreeCleanup.On }),
	numberKey("worktree-cleanup-inactive-days", "remove a worktree with no commit or checkout in it for that many days; 0 for never", func(s *Settings) float64 { return float64(s.WorktreeCleanup.InactiveDays) }, func(s *Settings, n float64) { s.WorktreeCleanup.InactiveDays = int(n) }),
	boolKey("worktree-cleanup-merged", "remove a worktree once its branch's pull request on GitHub is merged, at the commit the worktree is on", func(s *Settings) *bool { return &s.WorktreeCleanup.Merged }),
	boolKey("worktree-cleanup-unchanged", "remove a worktree with no commit of its own beyond the default branch", func(s *Settings) *bool { return &s.WorktreeCleanup.Unchanged }),
	boolKey("worktree-cleanup-closed", "remove a worktree once no session is left in it", func(s *Settings) *bool { return &s.WorktreeCleanup.Closed }),
	{name: "worktree-cleanup-project", doc: "<folder>=<rules>: a project's own worktree cleanup, by the project's folder, over worktree-cleanup-enabled and its rules: off, or on with any of inactive:<days>, merged, unchanged and closed, comma-separated; repeat it", list: true,
		get: func(s *Settings) []string {
			var out []string
			for _, dir := range slices.Sorted(maps.Keys(s.ProjectCleanup)) {
				out = append(out, dir+"="+cleanupRules(s.ProjectCleanup[dir]))
			}
			return out
		},
		set: func(s *Settings, v []string) error {
			s.ProjectCleanup = nil
			var bad []string
			for _, line := range v {
				// A folder may hold =, the rules never do.
				i := strings.LastIndex(line, "=")
				if i < 0 {
					if strings.TrimSpace(line) != "" {
						bad = append(bad, fmt.Sprintf("%q is not <folder>=<rules>", line))
					}
					continue
				}
				dir := strings.TrimSpace(line[:i])
				w, err := parseCleanupRules(line[i+1:])
				if dir == "" || err != nil {
					bad = append(bad, fmt.Sprintf("%q: %v", line, err))
					continue
				}
				if s.ProjectCleanup == nil {
					s.ProjectCleanup = map[string]WorktreeCleanup{}
				}
				s.ProjectCleanup[CleanupKey(dir)] = w
			}
			if bad != nil {
				return fmt.Errorf("%s", strings.Join(bad, "; "))
			}
			return nil
		}},
	choiceKey("diff-layout", "the changes panel's diffs: unified while the panel is narrow and side by side once it's wide, or always one", func(s *Settings) *string { return &s.DiffLayout }, "auto", "unified", "split"),
	boolKey("wrap-lines", "wrap the long lines of the viewer's diffs and files rather than scrolling them sideways", func(s *Settings) *bool { return &s.WrapLines }),
	stringKey("commit-message-command", "the command that writes a commit message of what is staged, run in your shell and given the prompt on its stdin, as llm -m gpt-5; {session} in it is the id of the pane's agent's conversation, to fork it, as cc -p --resume {session} --fork-session: empty for a fork of that conversation, else a new run of Claude Code's or Codex's", func(s *Settings) *string { return &s.CommitMessageCommand }),
	textKey("commit-message-prompt", "how a commit message is written, over Kero's own, with \\n between lines; empty for Kero's", func(s *Settings) *string { return &s.CommitMessagePrompt }),
	textKey("pr-message-prompt", "how a pull request's title and description are written, over Kero's own, with \\n between lines; empty for Kero's", func(s *Settings) *string { return &s.PRMessagePrompt }),
	textKey("pr-review-prompt", "what the agent that reviews a pull request is asked, with \\n between lines; {number}, {url}, {title}, {branch}, {base}, {author} and {ticket} in it are the pull request's; empty for Kero's", func(s *Settings) *string { return &s.ReviewPrompt }),
	textKey("pr-guide-prompt", "what the agent that writes a pull request's review guide, the tour in its Guide tab, is asked, with \\n between lines; {number}, {url}, {title}, {branch}, {base}, {author} and {ticket} in it are the pull request's; empty for Kero's", func(s *Settings) *string { return &s.GuidePrompt }),
	reviewKey("review-command", "<owner>/<name>=<command>: the command that starts the agent that reviews a pull request of that GitHub repository, in a new session, given the prompt as one argument: in place of {prompt}, else after the command; {number}, {url}, {title}, {branch}, {base}, {author} and {ticket} in it are the pull request's", func(r *ReviewSetup) *string { return &r.Command }),
	choiceKey("pr-notify", "which new pull requests of your projects' GitHub repositories notify you: those your review is asked of, every one another opens, or none, which stops checking", func(s *Settings) *string { return &s.PRNotify }, "review", "all", "off"),
	numberKey("pr-poll-interval", "how often Kero checks for new pull requests, in minutes", func(s *Settings) float64 { return float64(s.PRPollMinutes) }, func(s *Settings, n float64) { s.PRPollMinutes = int(n) }),
	choiceKey("pr-watch-wake", "what of a session's pull request wakes the agent in the session: its checks failing or passing, new comments and merge conflicts; only failing checks and merge conflicts; or nothing, which stops watching", func(s *Settings) *string { return &s.PRWatchWake }, "all", "failures", "off"),
	reviewKey("review-prompt", "<owner>/<name>=<prompt>: what that agent is asked, with \\n between lines; {number}, {url}, {title}, {branch}, {base}, {author} and {ticket} in it are the pull request's", func(r *ReviewSetup) *string { return &r.Prompt }),
	reviewKey("repo-commit-message-prompt", "<owner>/<name>=<prompt>: how a commit message of that GitHub repository is written, over commit-message-prompt, with \\n between lines", func(r *ReviewSetup) *string { return &r.CommitPrompt }),
	reviewKey("repo-pr-message-prompt", "<owner>/<name>=<prompt>: how a pull request's title and description of that GitHub repository are written, over pr-message-prompt, with \\n between lines", func(r *ReviewSetup) *string { return &r.PRPrompt }),
	reviewKey("repo-merge-method", "<owner>/<name>=<method>: how a pull request of that GitHub repository merges by default, merge, squash or rebase; none for the first the repository allows of squash, merge and rebase", func(r *ReviewSetup) *string { return &r.MergeMethod }),
	stringKey("editor", "the command Open in Editor runs with a file's path, as code or zed: empty for the app the system opens the file with, or a folder in the one it opens text files with", func(s *Settings) *string { return &s.Editor }),
	boolKey("files-hidden", "show dotfiles in the Files view", func(s *Settings) *bool { return &s.HiddenFiles }),
	boolKey("browser-block-ads", "block ads and trackers in browser panes, with the browser-filter-list lists", func(s *Settings) *bool { return &s.BlockAds }),
	{name: "browser-filter-list", doc: "a filter list browser-block-ads blocks with: " + strings.Join(adListIDs(), ", ") + ", or a list's https URL; repeat it, and leave it empty for none", list: true,
		get: func(s *Settings) []string {
			if len(s.AdLists) == 0 {
				return []string{""} // none, rather than the defaults
			}
			return slices.Clone(s.AdLists)
		},
		set: func(s *Settings, v []string) error {
			s.AdLists = []string{}
			var bad []string
			for _, id := range v {
				switch _, ok := adblock.Find(id); {
				case id == "":
					s.AdLists = s.AdLists[:0] // an empty value clears the lists before it
				case !ok:
					bad = append(bad, fmt.Sprintf("%q is no list", id))
				case !slices.Contains(s.AdLists, id):
					s.AdLists = append(s.AdLists, id)
				}
			}
			if bad != nil {
				return fmt.Errorf("%s", strings.Join(bad, "; "))
			}
			return nil
		}},
	boolKey("browser-devtools", "open a DevTools port on 127.0.0.1, which Playwright, chrome-devtools-mcp and Lighthouse drive the browser panes through, as Kero starts: Windows only; any program on this computer can then use the panes' pages and their sign-ins", func(s *Settings) *bool { return &s.DevTools }),
	numberKey("browser-devtools-port", "the port browser-devtools opens: 0 for one the browser picks, which kero browser devtools tells", func(s *Settings) float64 { return float64(s.DevToolsPort) }, func(s *Settings, n float64) { s.DevToolsPort = int(n) }),
	{name: "keybind", doc: "<keys>=<action>, over the defaults, as cmd+shift+d=pane.split.down; <keys>=unbind frees keys; see kero actions", list: true,
		get: func(s *Settings) []string {
			var out []string
			for _, a := range actions.All {
				k, ok := s.Shortcuts[a.ID]
				if !ok {
					continue
				}
				if k == "" {
					if a.Keys != "" {
						out = append(out, configKeys(a.Keys)+"=unbind")
					}
					continue
				}
				out = append(out, configKeys(k)+"="+a.ID)
			}
			return out
		},
		set: func(s *Settings, v []string) error {
			s.Shortcuts = nil
			sc := map[string]string{}
			var bad []string
			for _, b := range v {
				i := strings.LastIndex(b, "=")
				if i <= 0 {
					bad = append(bad, fmt.Sprintf("%q is not <keys>=<action>", b))
					continue
				}
				// Ghostty marks a global shortcut global:; kero's actions
				// know which are.
				keys, id := accelerator(strings.TrimPrefix(strings.TrimSpace(b[:i]), "global:")), strings.TrimSpace(b[i+1:])
				if id == "unbind" {
					for _, a := range actions.All {
						if strings.EqualFold(actions.Keys(a, sc), keys) {
							sc[a.ID] = ""
						}
					}
					continue
				}
				if _, ok := actions.Find(id); !ok {
					bad = append(bad, fmt.Sprintf("no action %q", id))
					continue
				}
				sc[id] = keys
			}
			if len(sc) > 0 {
				s.Shortcuts = sc
			}
			if bad != nil {
				return fmt.Errorf("%s", strings.Join(bad, "; "))
			}
			return nil
		}},
}

func keroThemeNames() []string {
	var names []string
	for _, t := range KeroThemes {
		names = append(names, t.Name)
	}
	return names
}

// legacyBackground is the key that chose kero's theme before theme took
// kero's themes by name, for theme = kero, then its default. parse reads
// it, and format writes theme in its place.
const legacyBackground = "background"

func adListIDs() []string {
	var ids []string
	for _, s := range adblock.Catalog {
		ids = append(ids, s.ID)
	}
	return ids
}

func findKey(name string) *key {
	for i := range keys {
		if keys[i].name == name {
			return &keys[i]
		}
	}
	return nil
}

// configKeys writes an accelerator as the file does: "CmdOrCtrl+Shift+D"
// as "cmd+shift+d".
func configKeys(accel string) string {
	parts := strings.Split(accel, "+")
	if strings.HasSuffix(accel, "++") {
		parts = append(parts[:len(parts)-2], "plus")
	}
	for i, p := range parts {
		switch strings.ToLower(p) {
		case "cmdorctrl", "commandorcontrol", "command":
			parts[i] = "cmd"
		case "control":
			parts[i] = "ctrl"
		case "option":
			parts[i] = "alt"
		default:
			parts[i] = strings.ToLower(p)
		}
	}
	return strings.Join(parts, "+")
}

// accelerator reads keys as the file writes them: "cmd+shift+d" as
// "CmdOrCtrl+Shift+D".
func accelerator(keys string) string {
	keys = strings.TrimSpace(keys)
	parts := strings.Split(keys, "+")
	if strings.HasSuffix(keys, "++") {
		parts = append(parts[:len(parts)-2], "plus")
	}
	names := map[string]string{
		"cmd": "CmdOrCtrl", "super": "CmdOrCtrl", "command": "CmdOrCtrl", "ctrl": "Ctrl", "control": "Ctrl",
		"alt": "Alt", "opt": "Alt", "option": "Alt", "shift": "Shift",
		"enter": "Enter", "return": "Enter", "tab": "Tab", "space": "Space", "backspace": "Backspace", "delete": "Delete",
		"escape": "Escape", "esc": "Escape", "up": "Up", "down": "Down", "left": "Left", "right": "Right",
		"home": "Home", "end": "End", "pageup": "PageUp", "pagedown": "PageDown", "plus": "Plus",
	}
	for i, p := range parts {
		l := strings.ToLower(strings.TrimSpace(p))
		if n, ok := names[l]; ok {
			parts[i] = n
		} else {
			parts[i] = strings.ToUpper(l)
		}
	}
	return strings.Join(parts, "+")
}

// line is a line of a configuration file.
type line struct {
	text       string
	key, value string // for a line setting a key
}

func parseLines(data string) []line {
	var out []line
	for _, raw := range strings.Split(strings.TrimRight(data, "\n"), "\n") {
		l := line{text: raw}
		t := strings.TrimSpace(raw)
		if t != "" && !strings.HasPrefix(t, "#") {
			if k, v, ok := strings.Cut(t, "="); ok {
				l.key = strings.TrimSpace(k)
				l.value = strings.TrimSpace(v)
				if len(l.value) >= 2 && l.value[0] == '"' && l.value[len(l.value)-1] == '"' {
					l.value = l.value[1 : len(l.value)-1]
				}
			} else {
				l.key = t // a key without a value: a problem
			}
		}
		if raw != "" || len(out) > 0 {
			out = append(out, l)
		}
	}
	if len(data) == 0 {
		return nil
	}
	return out
}

// retiredKeys are settings kero had, which a configuration may still set:
// they are let be, unread.
var retiredKeys = []string{"files-double-click", "files-pane", "files-preview"}

// parse reads a configuration over the defaults, with what it got wrong.
func parse(data string) (Settings, []string) {
	s := Default()
	var problems []string
	values := map[string][]string{}
	var order []string
	for n, l := range parseLines(data) {
		if l.key == "" {
			continue
		}
		if slices.Contains(retiredKeys, l.key) {
			continue
		}
		if findKey(l.key) == nil && l.key != legacyBackground {
			problems = append(problems, fmt.Sprintf("line %d: no setting %q", n+1, l.key))
			continue
		}
		if _, seen := values[l.key]; !seen {
			order = append(order, l.key)
		}
		values[l.key] = append(values[l.key], l.value)
	}
	if v := values[legacyBackground]; len(v) > 0 {
		order = slices.DeleteFunc(order, func(k string) bool { return k == legacyBackground })
		if bg := keroThemeName(v[len(v)-1]); bg != "" {
			s.LightTheme, s.DarkTheme = bg, bg
		} else if v[len(v)-1] != "" {
			problems = append(problems, fmt.Sprintf("%s: %q is none of %s", legacyBackground, v[len(v)-1], strings.Join(keroThemeNames(), ", ")))
		}
	}
	bg := s.LightTheme
	for _, name := range order {
		k := findKey(name)
		v := values[name]
		if !k.list && v[len(v)-1] == "" && name != "font-family" && name != "command" {
			continue // a key left empty keeps its default
		}
		if err := k.set(&s, v); err != nil {
			problems = append(problems, name+": "+err.Error())
		}
	}
	s.LightTheme, s.DarkTheme = keroTheme(s.LightTheme, bg), keroTheme(s.DarkTheme, bg)
	s.normalize()
	return s, problems
}

func quote(v string) string {
	if v == "" || strings.ContainsAny(v, "#") || strings.TrimSpace(v) != v {
		return strconv.Quote(v)
	}
	return v
}

// format writes s into a configuration, over the file's lines: a key the
// file sets takes its new values where it is; one the file leaves out is
// written at the end when it differs from its default. Comments, blank
// lines and keys kero does not know stay as they are.
func format(s Settings, data string) string {
	def := Default()
	lines := parseLines(data)
	written := map[string]bool{}
	var out []string
	emit := func(k *key) {
		for _, v := range k.get(&s) {
			out = append(out, k.name+" = "+quote(v))
		}
		written[k.name] = true
	}
	for _, l := range lines {
		k := findKey(l.key)
		if l.key == legacyBackground {
			k = findKey("theme") // theme holds it now
		}
		switch {
		case k == nil:
			out = append(out, l.text)
		case written[k.name]:
			// A list's other lines: its values went at its first.
		default:
			emit(k)
		}
	}
	if len(lines) == 0 {
		out = append(out, header...)
	}
	for i := range keys {
		k := &keys[i]
		if written[k.name] || slices.Equal(k.get(&s), k.get(&def)) {
			continue
		}
		emit(k)
	}
	return strings.Join(out, "\n") + "\n"
}

var header = []string{
	"# Kero's configuration, as Ghostty's: one setting a line, `key = value`.",
	"# It holds what differs from the defaults. Kero's Settings window edits",
	"# it in place, keeping your comments; what you save here applies at once.",
	"# `kero config show` lists every key, with its default.",
	"",
}

// Reference writes every key with its value in s, and what it does, as
// `kero config show` prints it.
func Reference(s Settings) string {
	var b strings.Builder
	for _, k := range keys {
		if k.doc != "" {
			b.WriteString("# " + k.doc + "\n")
		}
		vals := k.get(&s)
		if len(vals) == 0 {
			b.WriteString("# " + k.name + " =\n")
		}
		for _, v := range vals {
			b.WriteString(k.name + " = " + quote(v) + "\n")
		}
		b.WriteString("\n")
	}
	return b.String()
}

// Get returns a setting's values, as the configuration file writes them,
// by its key: one, or a list's, as kero config get prints them.
func Get(name string) ([]string, error) {
	k := findKey(name)
	if k == nil {
		return nil, fmt.Errorf("no setting %q (kero config show lists them)", name)
	}
	s := Load()
	return k.get(&s), nil
}

// Set sets a setting by its key, as a line of the file sets it, and saves
// the file, keeping the rest of it as it is: a list takes a value each,
// none to empty it; another key takes the values as one, joined by
// spaces, none for its default. The app reads it at once, as it reads
// what the user saves.
func Set(name string, values []string) error {
	k := findKey(name)
	if k == nil {
		return fmt.Errorf("no setting %q (kero config show lists them)", name)
	}
	s := Load()
	switch {
	case k.list:
	case len(values) == 0:
		def := Default()
		values = k.get(&def)
	default:
		values = []string{strings.Join(values, " ")}
	}
	if !k.list && len(values) == 0 {
		values = []string{""}
	}
	if err := k.set(&s, values); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return Save(s)
}

// IsList reports whether a key repeats, a value a line.
func IsList(name string) bool {
	k := findKey(name)
	return k != nil && k.list
}
