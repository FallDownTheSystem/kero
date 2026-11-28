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

const browserToolsJS = `async ([name, input, origin, timeout]) => {
  if (origin && location.origin !== origin) throw new Error('Page origin changed; no tool was called');
  const ctx = document.modelContext;
  if (!ctx?.getTools) throw new Error('WebMCP discovery is unavailable on this page');
  const tools = (await ctx.getTools()).filter(t => t.source === window);
  if (!name) return tools.map(({name, title, description, inputSchema, outputSchema, annotations, origin}) =>
    ({name, title, description, inputSchema, outputSchema, annotations, origin}));
  const tool = tools.find(t => t.name === name);
  if (!tool) throw new Error('No tool named ' + name + ' on this page');
  if (!ctx.executeTool) throw new Error('WebMCP calls are unavailable on this page');
  return await ctx.executeTool(tool, JSON.parse(input), {signal: AbortSignal.timeout(timeout)});
}`
