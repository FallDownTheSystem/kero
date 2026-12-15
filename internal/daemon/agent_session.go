package daemon

import (
	"encoding/json"
	"os"
	"path/filepath"

	"kero/internal/proto"
)

// noConversation is why a pane's agent can't be resumed elsewhere, after
// "pane <id>": no agent's hook told its conversation, and none was found.
const noConversation = "runs no agent's conversation that kero resumes: kero skill setup installs the hook by which an agent tells its conversation, for one started after it"

// agentSessionOf is the conversation of the agent in pn, to resume: the
// one its hook told (pane.agentSession), else, as of an agent whose hook
// isn't installed where its launcher looks, or failed, the one Claude
// Code itself records for its process under the pane's shell. That one is
// read anew each time, and the pane doesn't keep it: without the hook,
// nothing tells when the agent goes on to another conversation.
func (d *Daemon) agentSessionOf(pn *pane) (proto.AgentSession, bool) {
	told := func() (as proto.AgentSession, agent string, shell, fg int) {
		pn.mu.Lock()
		defer pn.mu.Unlock()
		if pn.info.AgentSession != nil {
			as = *pn.info.AgentSession
		}
		return as, pn.info.Agent, pn.shellPID, pn.fgPGID
	}
	as, agent, shell, fg := told()
	if resumable(&as) {
		return as, true
	}
	if agent != "claude" {
		return as, false
	}
	found := proto.AgentSession{Agent: agent, ID: claudeSessionUnder(shell, fg)}
	// The hook's word, come while the files were read, is the last.
	if as, _, _, _ := told(); resumable(&as) {
		return as, true
	}
	return found, resumable(&found)
}

// claudeConfigDir is the folder Claude Code keeps its conversations and
// settings in.
func claudeConfigDir() string {
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		return dir
	}
	return filepath.Join(proto.Home(), ".claude")
}

// claudeSessionUnder is the conversation of the Claude Code that runs
// under the process shell, "" for none: Claude Code writes a file for
// each of its processes, sessions/<pid>.json, with its conversation. Of
// several, it is the one of the pane's foreground program fg, or of a
// process in line with it, as a shim and the program it starts are; else
// the nearest to the shell, as the outer of one that another started.
func claudeSessionUnder(shell, fg int) string {
	if shell <= 0 {
		return ""
	}
	files, _ := filepath.Glob(filepath.Join(claudeConfigDir(), "sessions", "*.json"))
	id, nearest, front := "", 0, false
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var rec struct {
			PID     int    `json:"pid"`
			Session string `json:"sessionId"`
		}
		if json.Unmarshal(b, &rec) != nil || rec.Session == "" {
			continue
		}
		n := generationsBelow(rec.PID, shell)
		if n == 0 {
			continue
		}
		inFront := fg > 0 && (rec.PID == fg || generationsBelow(rec.PID, fg) > 0 || generationsBelow(fg, rec.PID) > 0)
		if id == "" || inFront && !front || inFront == front && n < nearest {
			id, nearest, front = rec.Session, n, inFront
		}
	}
	return id
}

// generationsBelow tells how many generations the process pid is below
// its ancestor, 0 when it is none of its descendants, or gone.
func generationsBelow(pid, ancestor int) int {
	for n := 1; n <= 16 && pid > 1; n++ {
		if pid = procParent(pid); pid == ancestor {
			return n
		}
	}
	return 0
}
