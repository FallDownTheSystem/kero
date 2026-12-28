package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"kero/internal/proto"
)

func testAgy(t *testing.T) (home string, h agyHook) {
	t.Helper()
	home = t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("KERO_HOME", filepath.Join(home, "kero"))
	for _, it := range agentHooks("agy") {
		h, _ = it.(agyHook)
	}
	if want := filepath.Join(home, ".gemini", "config", "hooks.json"); h.file != want {
		t.Fatalf("file %q, want %q", h.file, want)
	}
	return home, h
}

// Kero's hook goes beside the user's, which stay as they were, and goes
// alone; one the user turned off stays off as it is updated.
func TestAgyHook(t *testing.T) {
	_, h := testAgy(t)
	os.MkdirAll(filepath.Dir(h.file), 0o755)
	mine := `"lint": {
    "Stop": [
      {
        "command": "./lint.sh"
      }
    ]
  }`
	was := "{\n  " + mine + "\n}\n"
	os.WriteFile(h.file, []byte(was), 0o644)
	if h.state() != "missing" {
		t.Fatalf("state %s before install", h.state())
	}
	if err := h.install(); err != nil {
		t.Fatal(err)
	}
	got := read(t, h.file)
	if h.state() != "current" || !strings.Contains(got, mine) {
		t.Fatalf("state %s after install:\n%s", h.state(), got)
	}
	var hooks map[string]struct {
		SessionStart, PreInvocation, Stop []struct{ Command string }
		PreToolUse, PostToolUse           []struct {
			Matcher string
			Hooks   []struct{ Command string }
		}
	}
	if err := json.Unmarshal([]byte(got), &hooks); err != nil {
		t.Fatal(err)
	}
	k := hooks["kero"]
	if len(k.SessionStart) != 1 || len(k.PreInvocation) != 1 || len(k.Stop) != 1 || !strings.HasSuffix(k.Stop[0].Command, " hook agy") ||
		len(k.PreToolUse) != 1 || k.PreToolUse[0].Matcher != "run_command" || len(k.PostToolUse) != 1 || len(k.PostToolUse[0].Hooks) != 1 {
		t.Errorf("hooks %+v", k)
	}

	os.WriteFile(h.file, []byte(strings.Replace(strings.Replace(got, `"kero": {`, `"kero": {"enabled": false,`, 1), `"timeout": 10`, `"timeout": 5`, 1)), 0o644)
	if h.state() != "outdated" {
		t.Errorf("state %s of an older hook", h.state())
	}
	if err := h.install(); err != nil {
		t.Fatal(err)
	}
	if h.state() != "current" || !strings.Contains(read(t, h.file), `"enabled": false`) {
		t.Errorf("state %s, turned on again:\n%s", h.state(), read(t, h.file))
	}

	if err := h.remove(); err != nil {
		t.Fatal(err)
	}
	if got := read(t, h.file); got != was {
		t.Errorf("removing left:\n%s", got)
	}
}

// Handlers of the user's own in the hook named kero stay, as it is
// installed, updated and removed.
func TestAgyHookKeepsUsersHandlers(t *testing.T) {
	_, h := testAgy(t)
	os.MkdirAll(filepath.Dir(h.file), 0o755)
	os.WriteFile(h.file, []byte(`{"kero": {"Stop": [{"command": "echo hook agy"}], "PreToolUse": [{"matcher": "*", "hooks": [{"command": "./check.sh"}]}]}}`), 0o644)
	var was, now any
	json.Unmarshal([]byte(read(t, h.file)), &was)
	if h.state() != "missing" {
		t.Errorf("state %s of the user's hook", h.state())
	}
	for range 2 {
		if err := h.install(); err != nil {
			t.Fatal(err)
		}
		got := read(t, h.file)
		if h.state() != "current" || !strings.Contains(got, `"echo hook agy"`) || !strings.Contains(got, "./check.sh") || strings.Count(got, `kero.exe\" hook agy`)+strings.Count(got, `/kero' hook agy`) != 5 {
			t.Fatalf("state %s:\n%s", h.state(), got)
		}
	}
	if err := h.remove(); err != nil {
		t.Fatal(err)
	}
	if json.Unmarshal([]byte(read(t, h.file)), &now); !reflect.DeepEqual(was, now) {
		t.Errorf("removing left:\n%s", read(t, h.file))
	}
}

// A skill of the user's own named kero, in the folder no older kero wrote
// to, is not replaced as a kero starts.
func TestSyncSkillLeavesUsersAgySkill(t *testing.T) {
	home, _ := testAgy(t)
	was := adoptCopies
	adoptCopies = func() bool { return true }
	t.Cleanup(func() { adoptCopies = was })
	os.MkdirAll(filepath.Join(home, ".gemini", "antigravity-cli"), 0o755)
	file := filepath.Join(skillDirs("agy")["agy"], "SKILL.md")
	os.MkdirAll(filepath.Dir(file), 0o755)
	os.WriteFile(file, []byte("mine"), 0o644)
	SyncSkill()
	if got := read(t, file); got != "mine" {
		t.Errorf("replaced with %.40q", got)
	}
	// A copy kero wrote, where it can't link, follows it.
	ref := filepath.Join(filepath.Dir(file), "reference", "reporting.md")
	os.MkdirAll(filepath.Dir(ref), 0o755)
	os.WriteFile(ref, []byte(skillMark+" -->\n"), 0o644)
	SyncSkill()
	if got := read(t, file); got == "mine" {
		t.Error("kero's copy is not updated")
	}
}

// agy's skill and hook come with it alone, and not when it isn't there.
func TestAgySkill(t *testing.T) {
	home, _ := testAgy(t)
	if _, ok := skillDirs("")["agy"]; ok {
		t.Error("a skill dir for agy, which is not installed")
	}
	os.MkdirAll(filepath.Join(home, ".gemini", "antigravity-cli"), 0o755)
	if dir := skillDirs("")["agy"]; dir != filepath.Join(home, ".gemini", "config", "skills", "kero") {
		t.Errorf("skill %q", dir)
	}
	for _, it := range agentHooks("agents") {
		if it.name() == "agy" {
			t.Error("agy's hook goes with the shared skill")
		}
	}
}

func TestAgyTurn(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want proto.TurnParams
	}{
		{`{"terminationReason":"NO_TOOL_CALL","fullyIdle":true}`, proto.TurnParams{End: proto.TurnDone, HasBackground: true, Take: true}},
		{`{"terminationReason":"NO_TOOL_CALL","fullyIdle":false}`, proto.TurnParams{End: proto.TurnDone, HasBackground: true, Background: "background tasks", Take: true}},
		{`{"terminationReason":"NO_TOOL_CALL","executionNum":8}`, proto.TurnParams{End: proto.TurnDone}},
		{`{"terminationReason":"USER_CANCELED"}`, proto.TurnParams{End: proto.TurnInterrupted}},
		{`{"terminationReason":"ERROR","error":"quota"}`, proto.TurnParams{End: proto.TurnFailed, Error: "quota"}},
	} {
		var in agyInput
		if err := json.Unmarshal([]byte(tc.in), &in); err != nil {
			t.Fatal(err)
		}
		got := in.turn(time.Now())
		got.PID, got.At, got.Agent = 0, 0, ""
		if got != tc.want {
			t.Errorf("%s: %+v, want %+v", tc.in, got, tc.want)
		}
	}
}

// Outside Kero, for a subagent and for input it can't read, the hook
// answers with an empty object, which changes nothing.
func TestAgyEventNothing(t *testing.T) {
	testAgy(t)
	for _, tc := range []struct{ pane, in string }{
		{"", `{"hookEventName":"Stop","conversationId":"a","rootConversationId":"a"}`},
		{"p1", `{"hookEventName":"Stop","conversationId":"b","rootConversationId":"a"}`},
		{"p1", `{"hookEventName":"PreInvocation","conversationId":"a","invocationNum":2}`},
		{"p1", `{"hookEventName":"PreToolUse","conversationId":"a","toolCall":{"id":"1","name":"run_command","args":{"CommandLine":"echo hi"}}}`},
		{"", `{"hookEventName":"PreToolUse","conversationId":"a","toolCall":{"id":"1","name":"run_command","args":{"CommandLine":"go test ./..."}}}`},
		{"p1", `no json`},
	} {
		var out bytes.Buffer
		if err := agyEvent(strings.NewReader(tc.in), &out, tc.pane, time.Now()); err != nil || out.String() != "{}\n" {
			t.Errorf("%s: %q, %v", tc.in, out.String(), err)
		}
	}
	if cmd := heavyCommand(agyInput{}.tool()); cmd != "" {
		t.Errorf("a command %q of no call", cmd)
	}
}
