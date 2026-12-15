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
// Code itself records for its process under the pane's shell, which the
// pane keeps from then on.
func (d *Daemon) agentSessionOf(pn *pane) (proto.AgentSession, bool) {
	pn.mu.Lock()
	var as proto.AgentSession
	if pn.info.AgentSession != nil {
		as = *pn.info.AgentSession
	}
	agent, shell := pn.info.Agent, pn.shellPID
	pn.mu.Unlock()
	if resumable(&as) {
		return as, true
	}
	if agent != "claude" {
		return as, false
	}
	found := proto.AgentSession{Agent: agent, ID: claudeSessionUnder(shell)}
	if !resumable(&found) {
		return as, false
	}
	pn.mu.Lock()
	if pn.info.AgentSession == nil && pn.info.Agent == agent {
		pn.info.AgentSession = &found
	}
	pn.mu.Unlock()
	d.changed()
	return found, true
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
// several, as one that another started, it is the nearest to the shell's.
func claudeSessionUnder(shell int) string {
	if shell <= 0 {
		return ""
	}
	files, _ := filepath.Glob(filepath.Join(claudeConfigDir(), "sessions", "*.json"))
	id, nearest := "", 0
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
		if n := generationsBelow(rec.PID, shell); n > 0 && (id == "" || n < nearest) {
			id, nearest = rec.Session, n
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
