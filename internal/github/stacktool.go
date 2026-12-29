package github

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// ErrNoStackTool: gh has no stack extension, GitHub's own, which moves the
// branches of a stack.
var ErrNoStackTool = errors.New("the GitHub CLI's stack extension isn't installed: install it with gh extension install github/gh-stack")

// ErrStackConflict: gh stack stopped at a conflict, which its --continue
// goes on from, and its --abort undoes.
var ErrStackConflict = errors.New("the rebase conflicts")

// HasStackTool tells that gh has the stack extension.
func HasStackTool(ctx context.Context) bool {
	_, err := run(ctx, "", "", "stack", "--version")
	return err == nil
}

// InstallStackTool installs gh's stack extension.
func InstallStackTool(ctx context.Context) error {
	_, err := run(ctx, "", "", "extension", "install", "github/gh-stack")
	return err
}

// StackTool runs gh stack in dir, a worktree of r's.
func StackTool(ctx context.Context, dir string, r Repo, args ...string) error {
	gh, err := exec.LookPath("gh")
	if err != nil {
		return ErrNoGH
	}
	cmd := exec.CommandContext(ctx, gh, append([]string{"stack"}, args...)...)
	cmd.Dir = dir
	// A rebase that goes on opens no editor for a commit's message.
	cmd.Env = append(os.Environ(), "GH_REPO="+r.Slug(), "GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1", "GH_SPINNER_DISABLED=1", "NO_COLOR=1",
		"GIT_TERMINAL_PROMPT=0", "GIT_EDITOR=true")
	hide(cmd)
	var said bytes.Buffer
	cmd.Stdout, cmd.Stderr = &said, &said
	err = cmd.Run()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return nil
	case ctx.Err() != nil:
		return fmt.Errorf("gh stack %s: %w", args[0], ctx.Err())
	case errors.As(err, &exit) && exit.ExitCode() == 3:
		return ErrStackConflict
	case strings.Contains(said.String(), `unknown command "stack"`):
		return ErrNoStackTool
	}
	// Its errors are the lines marked ✗, else the last it said.
	var why []string
	lines := strings.Split(strings.TrimSpace(said.String()), "\n")
	for _, l := range lines {
		if e, ok := strings.CutPrefix(strings.TrimSpace(l), "✗ "); ok {
			why = append(why, e)
		}
	}
	if len(why) == 0 {
		why = lines[len(lines)-1:]
	}
	return fmt.Errorf("gh stack %s: %s", args[0], strings.Join(why, "; "))
}
