package proto

type (
	// HandoffParams move the session of Pane (kero worktree handoff), with
	// its agent's conversation, to another checkout of its repository: the
	// main checkout with Main, else the worktree Branch names, which is a
	// worktree's branch or its folder, or a branch with no worktree yet,
	// which gets one as CreateParams.Worktree and Base make one. Once the
	// agent's turn ends, it starts again there, resuming its conversation,
	// and goes on with Prompt when there is one.
	HandoffParams struct {
		Pane   string `json:"pane"`
		Branch string `json:"branch,omitempty"`
		Main   bool   `json:"main,omitempty"`
		Base   string `json:"base,omitempty"`
		Prompt string `json:"prompt,omitempty"`
	}
	// HandoffResult is the checkout the session moves to, as a Worktree
	// (the main checkout's Path is its Main), and Dir, the folder of it
	// the agent starts again in: the one it worked in, of that checkout.
	// Made: kero made the worktree for this move, which makes it the
	// session's own. From is the checkout the session leaves, with Stay
	// files changed there that stay; Left: it was the session's own, which
	// the app asks about once the agent moved (Session.Left). Others are
	// the other sessions working in the checkout it moves to.
	HandoffResult struct {
		Worktree
		Session string   `json:"session"`
		Pane    string   `json:"pane"`
		Dir     string   `json:"dir"`
		Made    bool     `json:"made,omitempty"`
		ToMain  bool     `json:"toMain,omitempty"`
		From    string   `json:"from,omitempty"`
		Stay    int      `json:"stay,omitempty"`
		Left    bool     `json:"left,omitempty"`
		Others  []string `json:"others,omitempty"`
	}
	// LeftParams answer for the worktree session ID left (Session.Left),
	// the one at Path, as the user was asked of it, else the first:
	// Remove removes it, as closing its session would, unless a session
	// works in it, and unless changes it would lose need Force; without
	// Remove it stays, and is the session's no more.
	LeftParams struct {
		ID     string `json:"id"`
		Path   string `json:"path,omitempty"`
		Remove bool   `json:"remove,omitempty"`
		Force  bool   `json:"force,omitempty"`
	}
)
