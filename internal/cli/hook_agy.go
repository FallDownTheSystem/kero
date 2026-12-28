package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"slices"
	"strings"
	"time"

	"kero/internal/client"
	"kero/internal/convsearch"
	"kero/internal/proto"
)

// The hooks of agy, Google's Antigravity CLI, which has events, input,
// output and a file of its own shape. It tells no session as it starts or
// resumes a conversation, only as the first prompt comes: SessionStart for
// a new conversation, and PreInvocation, before each call of the model,
// for a resumed one. It tells no turn the user interrupts, which its
// status report (OSC 7501) shows instead.

// agyInput is what agy gives its hooks, of the fields kero reads.
type agyInput struct {
	Event        string `json:"hookEventName"`
	Conversation string `json:"conversationId"`
	// Root is the conversation a subagent's belongs to; an agy before
	// 1.5.22 gives none.
	Root string `json:"rootConversationId"`
	Cwd  string `json:"cwd"`
	// Invocation counts the model's calls of a turn, from 0.
	Invocation int `json:"invocationNum"`
	ToolCall   struct {
		ID   string `json:"id"`
		Name string `json:"name"`
		Args struct {
			CommandLine string `json:"CommandLine"`
		} `json:"args"`
	} `json:"toolCall"`
	// Of Stop: why the turn ended, how many times hooks made it go on, and
	// whether nothing of it runs in the background.
	Reason    string `json:"terminationReason"`
	Error     string `json:"error"`
	Execution int    `json:"executionNum"`
	FullyIdle *bool  `json:"fullyIdle"`
}

// agyContinues is how many times in a row a turn's end takes messages:
// agy ends a turn its Stop hooks made go on 10 times, whatever they say,
// and would lose the message. The next go when it is at its prompt.
const agyContinues = 8

// tool is the call of agy's shell tool as Claude Code's hooks give theirs,
// for heavy-slots.
func (in agyInput) tool() hookInput {
	input, _ := json.Marshal(map[string]string{"command": in.ToolCall.Args.CommandLine})
	return hookInput{Session: in.Conversation, Cwd: in.Cwd, ToolName: in.ToolCall.Name, ToolInput: input, ToolUseID: in.ToolCall.ID}
}

// turn is the turn's end as kerod takes it.
func (in agyInput) turn(at time.Time) proto.TurnParams {
	p := proto.TurnParams{PID: os.Getpid(), Agent: "agy", Session: in.Conversation, Dir: in.Cwd, End: proto.TurnDone, At: at.UnixMilli()}
	switch {
	case in.Reason == "USER_CANCELED":
		p.End = proto.TurnInterrupted
	case in.Reason == "ERROR" || in.Error != "":
		p.End, p.Error = proto.TurnFailed, in.Error
	default:
		p.Take = in.Execution < agyContinues
		if in.FullyIdle != nil {
			p.HasBackground = true
			if !*in.FullyIdle {
				p.Background = "background tasks"
			}
		}
	}
	return p
}

// agyEvent handles an event of agy's, read from r, and answers it on w: an
// object always, as agy takes no output for a hook that failed.
func agyEvent(r io.Reader, w io.Writer, pane string, started time.Time) error {
	var in agyInput
	json.NewDecoder(io.LimitReader(r, 16<<20)).Decode(&in)
	out := map[string]any{}
	given := func() {}
	switch in.Event {
	case "PreToolUse", "PostToolUse":
		if pane == "" {
			break // outside Kero, whose slots hold no build there
		}
		if in.Event == "PostToolUse" {
			freeHeavy("agy", in.tool())
			break
		}
		// allow leaves the call to agy's own permissions.
		if note := heavyNote("agy", in.tool(), pane); note != "" {
			out["decision"], out["reason"] = "allow", note
		}
	default:
		start := in.Event == "SessionStart" || in.Event == "PreInvocation" && in.Invocation == 0
		if pane == "" || in.Conversation == "" || in.Root != "" && in.Root != in.Conversation || !start && in.Event != "Stop" {
			break
		}
		if c, err := client.Connect(true); err == nil {
			defer c.Close()
			agyTurn(c, in, started, out)
			if out["decision"] != nil {
				given = func() { c.Call("pane.taken", nil, nil) }
			}
		}
	}
	if err := json.NewEncoder(w).Encode(out); err != nil {
		return err
	}
	given()
	return nil
}

// agyTurn tells kerod, on c, of the conversation's own turns, and puts in
// out what agy is to be told.
func agyTurn(c *client.Client, in agyInput, started time.Time, out map[string]any) {
	if in.Event == "Stop" {
		p := in.turn(started)
		// Read now, as a turn that goes on writes past it. One not written
		// yet kerod reads later.
		if r, err := convsearch.LastReply(proto.Home(), "agy", in.Conversation); err == nil && r.Text != "" && p.End == proto.TurnDone {
			p.Reply, p.HasReply = r.Text, true
		}
		var res proto.TurnResult
		if c.Call("pane.turn", p, &res) == nil && res.Message != "" {
			out["decision"], out["reason"] = "continue", res.Message
		}
		return
	}
	var r proto.AgentSessionResult
	if c.Call("pane.agentSession", proto.AgentSessionParams{PID: os.Getpid(), Agent: "agy", Session: in.Conversation, Dir: in.Cwd}, &r) != nil {
		return
	}
	if in.Event == "SessionStart" {
		forgetAgentName(c, r.Pane, r.Session)
	} else {
		c.Call("pane.prompted", proto.TurnParams{PID: os.Getpid(), Agent: "agy", Session: in.Conversation, Dir: in.Cwd, At: started.UnixMilli()}, nil)
	}
	// Once for each time the conversation comes to a pane: what a hook
	// injects stays in the conversation.
	if r.New {
		out["injectSteps"] = []any{map[string]any{"systemMessage": map[string]string{
			"systemMessage": hookContext(c, r.Pane, r.Session, r.Away),
		}}}
	}
}

// agyHook is kero's hook in agy's hooks.json, which holds hooks by name,
// each with its handlers by event.
type agyHook struct{ file string }

func (h agyHook) name() string { return "agy" }
func (h agyHook) kind() string { return "hook" }
func (h agyHook) path() string { return h.file }

// agyHookName is the name of kero's hook.
const agyHookName = "kero"

func (h agyHook) as() agentHook { return agentHook{"agy", h.file} }

// hook is kero's hook as it is written. agy waits for each of its
// handlers.
func (h agyHook) hook() object {
	handler := func(timeout int) object {
		return object{{"type", marshal("command")}, {"command", marshal(h.as().command())}, {"timeout", marshal(timeout)}}
	}
	list := func(o object) json.RawMessage { return marshal([]object{o}) }
	tool := func(timeout int) json.RawMessage {
		return list(object{{"matcher", marshal("run_command")}, {"hooks", list(handler(timeout))}})
	}
	return object{
		{"SessionStart", list(handler(10))},
		{"PreInvocation", list(handler(10))},
		{"Stop", list(handler(10))},
		{"PreToolUse", tool(heavyTimeout)},
		{"PostToolUse", tool(10)},
	}
}

// split is the hook named kero without kero's handlers, and whether it had
// any: the user may have handlers of their own in it, or a hook of their
// own by that name.
func (h agyHook) split(raw json.RawMessage) (rest object, had bool, err error) {
	hook, err := parseObject(raw)
	if err != nil {
		return nil, false, err
	}
	ours := func(o object) bool {
		var command string
		json.Unmarshal(o.get("command"), &command)
		return h.as().ours(command)
	}
	for _, e := range hook {
		var entries []object
		if json.Unmarshal(e.Val, &entries) != nil {
			rest = append(rest, e)
			continue
		}
		var kept []object
		dropped := false
		for _, entry := range entries {
			var handlers []object
			if json.Unmarshal(entry.get("hooks"), &handlers) != nil {
				if ours(entry) {
					dropped = true
				} else {
					kept = append(kept, entry)
				}
				continue
			}
			n := len(handlers)
			if handlers = slices.DeleteFunc(handlers, ours); len(handlers) < n {
				dropped = true
				if len(handlers) == 0 {
					continue
				}
				entry = entry.set("hooks", marshal(handlers))
			}
			kept = append(kept, entry)
		}
		had = had || dropped
		switch {
		case !dropped:
			rest = append(rest, e)
		case len(kept) > 0:
			rest = append(rest, member{e.Key, marshal(kept)})
		}
	}
	return rest, had, nil
}

// join is a hook, rest, with kero's handlers after its own.
func (h agyHook) join(rest object) (object, error) {
	for _, e := range h.hook() {
		var entries, own []json.RawMessage
		if raw := rest.get(e.Key); raw != nil {
			if err := json.Unmarshal(raw, &entries); err != nil {
				return nil, fmt.Errorf("%s: %s of %s: %w", proto.ShortDir(h.file), e.Key, agyHookName, err)
			}
		}
		json.Unmarshal(e.Val, &own)
		rest = rest.set(e.Key, marshal(append(entries, own...)))
	}
	return rest, nil
}

func (h agyHook) state() string {
	hooks, _, err := h.read()
	if err != nil {
		return "missing"
	}
	raw := hooks.get(agyHookName)
	rest, had, err := h.split(raw)
	if err != nil || !had {
		return "missing"
	}
	want, err := h.join(rest)
	if err != nil {
		return "outdated"
	}
	// By event, whose order says nothing.
	var got, wanted map[string]any
	json.Unmarshal(raw, &got)
	json.Unmarshal(want.marshal(), &wanted)
	if !reflect.DeepEqual(got, wanted) {
		return "outdated"
	}
	return "current"
}

// read reads the file's hooks, none when it isn't there, and its bytes.
func (h agyHook) read() (object, []byte, error) {
	b, err := os.ReadFile(h.file)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, nil, err
	}
	hooks, err := parseObject(bytes.TrimPrefix(b, []byte("\ufeff")))
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", proto.ShortDir(h.file), err)
	}
	return hooks, b, nil
}

func (h agyHook) install() error {
	linkCLI()
	hooks, old, err := h.read()
	if err != nil {
		return err
	}
	// One the user turned off, in agy's /hooks, stays so.
	rest, _, err := h.split(hooks.get(agyHookName))
	if err != nil {
		return fmt.Errorf("%s: %s: %w", proto.ShortDir(h.file), agyHookName, err)
	}
	hook, err := h.join(rest)
	if err != nil {
		return err
	}
	return writeSettings(h.file, hooks.set(agyHookName, hook.marshal()), old)
}

func (h agyHook) remove() error {
	hooks, old, err := h.read()
	if err != nil {
		return err
	}
	rest, had, err := h.split(hooks.get(agyHookName))
	if err != nil || !had {
		return err
	}
	if len(rest) == 0 || len(rest) == 1 && rest[0].Key == "enabled" {
		hooks = hooks.del(agyHookName)
	} else {
		hooks = hooks.set(agyHookName, rest.marshal())
	}
	return writeSettings(h.file, hooks, old)
}

// agyInstalled tells whether agy has run on this machine, in its folder.
func agyInstalled(gemini string) bool {
	st, err := os.Stat(strings.TrimRight(gemini, `/\`) + string(os.PathSeparator) + "antigravity-cli")
	return err == nil && st.IsDir()
}
