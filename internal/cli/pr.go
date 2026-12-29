package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"kero/internal/client"
	"kero/internal/proto"
)

// prCommand runs kero pr: the draft review of a pull request, which the
// user posts from Kero; nothing here posts.
func prCommand(c *client.Client, args []string) error {
	if len(args) == 0 {
		return usageErr("kero pr list|review|link|unlink|status|state|merge|ready|draft|close|reopen|update-branch|delete-branch|checkout|stack|guide|comment|edit|delete|summary|show (see kero help)")
	}
	sub := args[0]
	switch sub {
	case "list", "ls":
		return prList(c, args[1:])
	case "review":
		return prReview(c, args[1:])
	case "stack":
		return prStackCommand(c, args[1:])
	}
	if sub == "guide" {
		return guideCommand(c, args[1:])
	}
	if sub == "link" || sub == "unlink" || sub == "status" {
		return prLinkCommand(c, args)
	}
	if _, ok := prActionCommands[sub]; ok {
		return prActionCommand(c, args)
	}
	f, err := parse(args[1:], map[string]string{"pr": "pr", "remote": "remote"}, map[string]string{"base": "base", "json": "json"})
	if err != nil {
		return err
	}
	// The repository is the caller's folder's, else the pane's; the pane,
	// too, finds the draft its agent writes when --pr names none.
	pane := current()
	if pane == "" && f.vals["pr"] == "" {
		return usageErr("kero pr %s: name the pull request with --pr <number>, outside a pane of Kero", sub)
	}
	p := proto.PRReviewParams{Pane: pane, Dir: callerDir(), Remote: f.vals["remote"]}
	if v := f.vals["pr"]; v != "" {
		n, err := strconv.Atoi(strings.TrimPrefix(v, "#"))
		if err != nil || n <= 0 {
			return usageErr("--pr takes a pull request's number, not %q", v)
		}
		p.Number = n
	}
	words := append(f.pos, f.rest...)
	text := func(from int) (string, error) {
		if len(words) <= from {
			return "", usageErr("no text: give it, or - to read it from stdin")
		}
		if len(words) == from+1 && words[from] == "-" {
			b, err := io.ReadAll(os.Stdin)
			return strings.TrimSpace(string(b)), err
		}
		return strings.Join(words[from:], " "), nil
	}
	id := func() (int, error) {
		if len(words) == 0 {
			return 0, usageErr("which comment? give its id, as kero pr show lists them")
		}
		n, err := strconv.Atoi(strings.TrimPrefix(words[0], "#"))
		if err != nil {
			return 0, usageErr("no comment %q: give its id, as kero pr show lists them", words[0])
		}
		return n, nil
	}
	switch sub {
	case "comment":
		if len(words) == 0 {
			return usageErr("kero pr comment <path>[:<line>[-<end>]] <text…|->")
		}
		body, err := text(1)
		if err != nil {
			return err
		}
		// A path alone is the file's.
		if !strings.Contains(words[0], ":") {
			p.Op, p.Comment = "comment", proto.PRDraftComment{Path: words[0], File: true, Body: body}
			break
		}
		path, start, line, err := linesOf(words[0])
		if err != nil {
			return err
		}
		side := "RIGHT"
		if f.set["base"] {
			side = "LEFT"
		}
		p.Op, p.Comment = "comment", proto.PRDraftComment{Path: path, Side: side, Start: start, Line: line, Body: body}
	case "edit":
		n, err := id()
		if err != nil {
			return err
		}
		body, err := text(1)
		if err != nil {
			return err
		}
		p.Op, p.Comment = "comment", proto.PRDraftComment{ID: n, Body: body}
	case "delete":
		n, err := id()
		if err != nil {
			return err
		}
		p.Op, p.ID = "delete", n
	case "summary":
		body, err := text(0)
		if err != nil {
			return err
		}
		p.Op, p.Summary = "summary", body
	case "show":
		p.Op = "get"
	default:
		return usageErr("no kero pr %s: link, unlink, status, comment, edit, delete, summary or show", sub)
	}
	var dr *proto.PRReviewDraft
	if err := c.Call("pr.review", p, &dr); err != nil {
		return err
	}
	switch {
	case dr == nil:
		return fmt.Errorf("no draft review: ask the user to click Start Draft on the pull request in Kero's Review view")
	case sub == "show" && f.set["json"]:
		b, _ := json.MarshalIndent(dr, "", "  ")
		fmt.Println(string(b))
	case sub == "show":
		printReview(dr)
	case sub == "comment" && p.Comment.ID == 0:
		cm := dr.Comments[len(dr.Comments)-1]
		fmt.Printf("draft comment %d on %s\n", cm.ID, placeOf(cm))
	default:
		fmt.Println("ok")
	}
	return nil
}

// linesOf reads path:line or path:start-end.
func linesOf(s string) (path string, start, line int, err error) {
	i := strings.LastIndex(s, ":")
	if i <= 0 {
		return "", 0, 0, usageErr("%q names no lines: give <path>:<line> or <path>:<start>-<end>", s)
	}
	path = s[:i]
	from, to, ranged := strings.Cut(s[i+1:], "-")
	if line, err = strconv.Atoi(from); err != nil || line <= 0 {
		return "", 0, 0, usageErr("%q names no lines: give <path>:<line> or <path>:<start>-<end>", s)
	}
	if ranged {
		start = line
		if line, err = strconv.Atoi(to); err != nil || line < start {
			return "", 0, 0, usageErr("%q names no lines: give <path>:<start>-<end>", s)
		}
	}
	return path, start, line, nil
}

// placeOf is where a comment is, as path:12 or path:10-12, the base's
// lines said so, or path (file).
func placeOf(c proto.PRDraftComment) string {
	if c.File {
		return c.Path + " (file)"
	}
	s := c.Path + ":" + strconv.Itoa(c.Line)
	if c.Start > 0 && c.Start < c.Line {
		s = c.Path + ":" + strconv.Itoa(c.Start) + "-" + strconv.Itoa(c.Line)
	}
	if c.Side == "LEFT" {
		s += " (base)"
	}
	return s
}

func printReview(dr *proto.PRReviewDraft) {
	fmt.Printf("%s#%d %s\n", dr.Repo, dr.Number, dr.Title)
	if dr.Summary != "" {
		fmt.Printf("\nsummary:\n%s\n", indent(dr.Summary))
	}
	if len(dr.Comments) == 0 {
		fmt.Println("\nno comments")
	}
	for _, c := range dr.Comments {
		fmt.Printf("\n%d  %s  [%s]\n%s\n", c.ID, placeOf(c), c.By, indent(c.Body))
	}
}

func indent(s string) string { return "    " + strings.ReplaceAll(s, "\n", "\n    ") }
