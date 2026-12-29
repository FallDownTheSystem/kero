package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Stacks: pull requests of one repository that each go into the branch of
// the one below, the lowest into the stack's base, which GitHub keeps as
// one thing and merges from the bottom up. gh knows nothing of them but
// through its API.

// Stack is a stack of pull requests on GitHub: Number is the stack's own,
// not a pull request's, Base the branch it lands on, and Layers its pull
// requests, the lowest first, those merged or closed too.
type Stack struct {
	Number int
	Base   string
	Layers []Layer
}

// Layer is a pull request of a stack. MergeState is as Actions', which
// GitHub works out against the stack's base; Behind, that its branch lacks
// the newest commit of the one below, without which it doesn't merge.
type Layer struct {
	Number     int
	Title      string
	URL        string
	State      string // OPEN, CLOSED or MERGED
	Draft      bool
	Head       string
	HeadOID    string
	Base       string
	MergeState string
	Checks     string // as PR's
	Review     string // as PR's
	Behind     bool
}

// Open returns the layers still open, the lowest first.
func (s Stack) Open() []Layer {
	var out []Layer
	for _, l := range s.Layers {
		if l.State == "OPEN" {
			out = append(out, l)
		}
	}
	return out
}

// UpTo returns the open layers a merge of pull request number takes: it,
// and each below; nil when it isn't an open one of the stack.
func (s Stack) UpTo(number int) []Layer {
	open := s.Open()
	i := slices.IndexFunc(open, func(l Layer) bool { return l.Number == number })
	return open[:i+1]
}

// HasStacks tells a host that has stacks: github.com, but no GitHub
// Enterprise Server yet.
func (r Repo) HasStacks() bool { return r.host() == "github.com" }

// Stacks returns r's open pull requests of its own branches, the latest
// updated first, 100 at most, by what is known of them without asking more
// (no merge state, checks nor review), and the stacks they are in.
func Stacks(ctx context.Context, dir string, r Repo) (open []Layer, stacks []Stack, err error) {
	if !r.HasStacks() {
		return nil, nil, nil
	}
	out, err := repoQuery(ctx, dir, r, "", `pullRequests(states: OPEN, first: 100, orderBy: {field: UPDATED_AT, direction: DESC}) { nodes { `+
		`number title url isDraft headRefName headRefOid baseRefName isCrossRepository stack { number } } } `)
	if err != nil {
		return nil, nil, err
	}
	var res struct {
		Data struct {
			Repository struct {
				PullRequests struct {
					Nodes []struct {
						Number    int    `json:"number"`
						Title     string `json:"title"`
						URL       string `json:"url"`
						Draft     bool   `json:"isDraft"`
						Head      string `json:"headRefName"`
						HeadOID   string `json:"headRefOid"`
						Base      string `json:"baseRefName"`
						CrossRepo bool   `json:"isCrossRepository"`
						Stack     *struct {
							Number int `json:"number"`
						} `json:"stack"`
					} `json:"nodes"`
				} `json:"pullRequests"`
			} `json:"repository"`
		} `json:"data"`
	}
	if err := json.Unmarshal(out, &res); err != nil {
		return nil, nil, fmt.Errorf("gh api graphql: %w", err)
	}
	var numbers []int
	seen := map[int]bool{}
	for _, n := range res.Data.Repository.PullRequests.Nodes {
		if n.CrossRepo {
			continue
		}
		open = append(open, Layer{Number: n.Number, Title: n.Title, URL: n.URL, State: "OPEN", Draft: n.Draft, Head: n.Head, HeadOID: n.HeadOID, Base: n.Base})
		if n.Stack != nil && !seen[n.Stack.Number] {
			seen[n.Stack.Number] = true
			numbers = append(numbers, n.Number)
		}
	}
	stacks, err = stacksOf(ctx, dir, r, numbers)
	return open, stacks, err
}

// StackOf returns the stack pull request number of r is in, nil for none.
func StackOf(ctx context.Context, dir string, r Repo, number int) (*Stack, error) {
	if !r.HasStacks() {
		return nil, nil
	}
	ss, err := stacksOf(ctx, dir, r, []int{number})
	if err != nil || len(ss) == 0 {
		return nil, err
	}
	return &ss[0], nil
}

// layerFields are what Layer is made of.
const layerFields = `number title url state isDraft headRefName headRefOid baseRefName mergeStateStatus reviewDecision ` +
	`commits(last: 1) { nodes { commit { statusCheckRollup { state } } } }`

// stacksOf returns the stack of each of the pull requests of numbers, in
// one query, then in another how each layer stands to the one below.
func stacksOf(ctx context.Context, dir string, r Repo, numbers []int) ([]Stack, error) {
	if len(numbers) == 0 {
		return nil, nil
	}
	var q strings.Builder
	for i, n := range numbers {
		fmt.Fprintf(&q, "s%d: pullRequest(number: %d) { stack { number baseRefName entries(first: 100) { nodes { position pullRequest { %s } } } } } ", i, n, layerFields)
	}
	out, err := repoQuery(ctx, dir, r, "", q.String())
	if err != nil {
		return nil, err
	}
	stacks, err := parseStacks(out, len(numbers))
	if err != nil {
		return nil, err
	}
	// A comparison takes the branch's name, which only the first answer has.
	q.Reset()
	var params strings.Builder
	var args []string
	at := map[string]*Layer{}
	for i := range stacks {
		s := &stacks[i]
		below := ""
		for j := range s.Layers {
			l := &s.Layers[j]
			if l.State != "OPEN" {
				continue
			}
			// The lowest is compared with nothing: a base that moved on keeps
			// no stack from merging.
			if below != "" {
				k := fmt.Sprintf("c%d", len(at))
				fmt.Fprintf(&params, ", $%s: String!", k)
				fmt.Fprintf(&q, "%s: pullRequest(number: %d) { baseRef { compare(headRef: $%s) { behindBy } } } ", k, l.Number, k)
				args = append(args, "-f", k+"="+l.Head)
				at[k] = l
			}
			below = l.Head
		}
	}
	if len(at) == 0 {
		return stacks, nil
	}
	out, err = repoQuery(ctx, dir, r, params.String(), q.String(), args...)
	if err != nil {
		return nil, err
	}
	var res struct {
		Data struct {
			Repository map[string]struct {
				BaseRef *struct {
					Compare *struct {
						BehindBy int `json:"behindBy"`
					} `json:"compare"`
				} `json:"baseRef"`
			} `json:"repository"`
		} `json:"data"`
	}
	if err := json.Unmarshal(out, &res); err != nil {
		return nil, fmt.Errorf("gh api graphql: %w", err)
	}
	for k, l := range at {
		if b := res.Data.Repository[k].BaseRef; b != nil && b.Compare != nil {
			l.Behind = b.Compare.BehindBy > 0
		}
	}
	return stacks, nil
}

// repoQuery asks GitHub's GraphQL API for fields of r, params declaring
// what args give besides the repository's name.
func repoQuery(ctx context.Context, dir string, r Repo, params, fields string, args ...string) ([]byte, error) {
	query := "query($owner: String!, $name: String!" + params + ") { repository(owner: $owner, name: $name) { " + fields + "} }"
	return api(ctx, dir, r, "", append([]string{"graphql", "-f", "query=" + query, "-f", "owner=" + r.Owner, "-f", "name=" + r.Name}, args...)...)
}

// ghLayer is a pull request of a stack as the query has it.
type ghLayer struct {
	Position int `json:"position"`
	PR       *struct {
		Number     int    `json:"number"`
		Title      string `json:"title"`
		URL        string `json:"url"`
		State      string `json:"state"`
		Draft      bool   `json:"isDraft"`
		Head       string `json:"headRefName"`
		HeadOID    string `json:"headRefOid"`
		Base       string `json:"baseRefName"`
		MergeState string `json:"mergeStateStatus"`
		Review     string `json:"reviewDecision"`
		Commits    struct {
			Nodes []struct {
				Commit struct {
					Rollup *struct {
						State string `json:"state"`
					} `json:"statusCheckRollup"`
				} `json:"commit"`
			} `json:"nodes"`
		} `json:"commits"`
	} `json:"pullRequest"`
}

// parseStacks reads the answer for n pull requests, aliased s0 on, leaving
// out those in no stack, and a stack another of them has.
func parseStacks(out []byte, n int) ([]Stack, error) {
	var res struct {
		Data struct {
			Repository map[string]*struct {
				Stack *struct {
					Number  int    `json:"number"`
					Base    string `json:"baseRefName"`
					Entries struct {
						Nodes []ghLayer `json:"nodes"`
					} `json:"entries"`
				} `json:"stack"`
			} `json:"repository"`
		} `json:"data"`
	}
	if err := json.Unmarshal(out, &res); err != nil {
		return nil, fmt.Errorf("gh api graphql: %w", err)
	}
	var stacks []Stack
	for i := range n {
		pr := res.Data.Repository["s"+strconv.Itoa(i)]
		if pr == nil || pr.Stack == nil || slices.ContainsFunc(stacks, func(s Stack) bool { return s.Number == pr.Stack.Number }) {
			continue
		}
		s := Stack{Number: pr.Stack.Number, Base: pr.Stack.Base}
		nodes := pr.Stack.Entries.Nodes
		slices.SortStableFunc(nodes, func(a, b ghLayer) int { return a.Position - b.Position })
		for _, e := range nodes {
			if e.PR == nil {
				continue
			}
			p := e.PR
			l := Layer{Number: p.Number, Title: p.Title, URL: p.URL, State: p.State, Draft: p.Draft, Head: p.Head, HeadOID: p.HeadOID,
				Base: p.Base, MergeState: p.MergeState, Review: p.Review}
			if c := p.Commits.Nodes; len(c) > 0 && c[0].Commit.Rollup != nil {
				// The rollup's own states are those checks sums up.
				l.Checks = checks([]ghCheck{{State: c[0].Commit.Rollup.State}})
			}
			s.Layers = append(s.Layers, l)
		}
		stacks = append(stacks, s)
	}
	return stacks, nil
}

// LinkStack makes a stack of r's open pull requests numbers, the lowest
// first, each of which goes into the branch of the one before. When those
// at the bottom are in a stack already, it puts the rest on top of it.
func LinkStack(ctx context.Context, dir string, r Repo, numbers []int) error {
	if len(numbers) < 2 {
		return errors.New("a stack takes two pull requests or more")
	}
	path := "repos/" + r.Owner + "/" + r.Name + "/stacks"
	have, err := StackOf(ctx, dir, r, numbers[0])
	if err != nil {
		return err
	}
	if have != nil {
		in := func(n int) bool { return slices.ContainsFunc(have.Layers, func(l Layer) bool { return l.Number == n }) }
		top := have.Layers[len(have.Layers)-1].Number
		numbers = slices.DeleteFunc(slices.Clone(numbers), in)
		if len(numbers) == 0 {
			return nil
		}
		path += fmt.Sprintf("/%d/add", have.Number)
		if err := postStack(ctx, dir, r, path, numbers); err != nil {
			return fmt.Errorf("adding to the stack on top of #%d: %w", top, err)
		}
		return nil
	}
	return postStack(ctx, dir, r, path, numbers)
}

func postStack(ctx context.Context, dir string, r Repo, path string, numbers []int) error {
	in, err := json.Marshal(struct {
		PRs []int `json:"pull_requests"`
	}{numbers})
	if err != nil {
		return err
	}
	_, err = api(ctx, dir, r, string(in), "--method", "POST", path, "--input", "-")
	return err
}

// mergeStep is how long a merge under way is left between looks at it.
const mergeStep = 2 * time.Second

// mergeAsync is GitHub's answer on a merge that runs in the background.
type mergeAsync struct {
	Status  string `json:"status"` // pending, merged, enqueued or failed
	Details struct {
		Message string `json:"message"`
		UUID    string `json:"uuid"`
		Head    string `json:"expected_head_sha"`
	} `json:"details"`
}

// MergeStack merges pull request number of r, one of a stack, with every
// open one below it: all of them, or none. It returns once GitHub did, or,
// queued, once they are in the base's merge queue, which merges them later.
// gh pr merge, and the call it makes, refuse those of a stack.
func MergeStack(ctx context.Context, dir string, r Repo, number int, m Merge) (queued bool, err error) {
	switch m.Method {
	case MethodMerge, MethodSquash, MethodRebase:
	default:
		return false, fmt.Errorf("no merge method %q", m.Method)
	}
	in, err := json.Marshal(struct {
		Method string `json:"merge_method"`
		Head   string `json:"sha,omitempty"`
	}{m.Method, m.Head})
	if err != nil {
		return false, err
	}
	path := fmt.Sprintf("repos/%s/%s/pulls/%d/merge-async", r.Owner, r.Name, number)
	out, err := api(ctx, dir, r, string(in), "--method", "PUT", path, "--input", "-")
	var got mergeAsync
	// gh fails on an answer that isn't a success, and still prints it: one
	// asked for already (409) is followed as this one would be, when it is
	// of the same commit.
	if jerr := json.Unmarshal(out, &got); err != nil {
		if jerr != nil || got.Details.UUID == "" || m.Head != "" && got.Details.Head != m.Head {
			return false, err
		}
		got.Status = "pending"
	} else if jerr != nil {
		return false, fmt.Errorf("gh api: %w", jerr)
	}
	uuid := got.Details.UUID
	for {
		switch got.Status {
		case "merged":
			return false, nil
		case "enqueued":
			return true, nil
		case "failed":
			return false, errors.New("GitHub didn't merge it: " + got.Details.Message)
		case "pending":
		default:
			return false, fmt.Errorf("GitHub's merge is %q, which kero doesn't know", got.Status)
		}
		if uuid == "" {
			return false, errors.New("GitHub gave no merge to wait for: look at the pull request there")
		}
		select {
		case <-time.After(mergeStep):
		case <-ctx.Done():
			return false, errors.New("GitHub is still merging: look again in a moment")
		}
		out, err := api(ctx, dir, r, "", path+"/"+uuid)
		if err != nil {
			return false, fmt.Errorf("asking how the merge goes: %w", err)
		}
		got = mergeAsync{}
		if err := json.Unmarshal(out, &got); err != nil {
			return false, fmt.Errorf("gh api: %w", err)
		}
	}
}
