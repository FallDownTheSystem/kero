// Package webmcp is the script that gives browser panes WebMCP: the page
// tools that kero browser tools lists and calls, in the top document and
// in its frames.
package webmcp

import (
	_ "embed"
	"strings"
)

//go:embed webmcp.js
var host string

// polyfill is @w3c/webmcp-polyfill 0.2.0's dist/polyfill.js, unchanged
// (Apache-2.0, polyfill.LICENSE), the build the WebMCP userscript pins.
//
//go:embed polyfill.js
var polyfill string

// Preload is the script a browser pane runs in every frame before the
// page's own scripts: top, Kero's own scripts for the top document, only
// there, then WebMCP.
func Preload(top string) string {
	return "if (window === window.top) {\n" + top + "\n}\n" + strings.Replace(host, "/* polyfill.js */", polyfill, 1)
}
