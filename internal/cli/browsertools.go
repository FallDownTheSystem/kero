package cli

import (
	"encoding/json"
	"io"
	"strings"
)

// Use the browser eval route so tools have exactly the same pane targeting,
// Remote Control checks and timeout as other page operations.
func browserToolsScript(pos, rest []string, stdin io.Reader, origin string, timeout int64) (string, error) {
	args := append(pos, rest...)
	const usage = "kero browser [target] tools list | tools call <name> [<JSON object> | -]"
	var name string
	input := "{}"
	switch {
	case len(args) == 1 && args[0] == "list":
	case (len(args) == 2 || len(args) == 3) && args[0] == "call" && args[1] != "":
		name = args[1]
		if len(args) == 3 {
			input = args[2]
			if input == "-" {
				b, err := io.ReadAll(stdin)
				if err != nil {
					return "", err
				}
				input = string(b)
			}
			input = strings.TrimSpace(input)
			if !strings.HasPrefix(input, "{") || !json.Valid([]byte(input)) {
				return "", usageErr("tools call expects a JSON object")
			}
		}
	default:
		return "", usageErr("%s", usage)
	}
	// Keep both values as strings until JSON.parse: even __proto__ in the
	// tool arguments is a data property, never JavaScript source.
	if timeout <= 0 {
		timeout = 10000 // browser eval's default timeout, in milliseconds
	}
	params, _ := json.Marshal([]any{name, input, origin, timeout})
	return "(" + browserToolsJS + ")(" + string(params) + ")", nil
}

// The top document's preload (internal/webmcp) keeps the tools of the page
// and of its frames, and the connections to frames, between calls.
const browserToolsJS = `async ([name, input, origin, timeout]) => {
  if (origin && location.origin !== origin) throw new Error('Page origin changed; no tool was called');
  const host = window.__keroWebMCP;
  if (!host) throw new Error('WebMCP discovery is unavailable on this page');
  return name ? await host.call(name, input, timeout) : await host.list();
}`
