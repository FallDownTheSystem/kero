package webmcp

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
)

// The polyfill is the build the WebMCP userscript pins, byte for byte.
func TestPolyfillPinned(t *testing.T) {
	sum := sha256.Sum256([]byte(polyfill))
	if got := hex.EncodeToString(sum[:]); got != "93b4db481cf395e39f9eb15797f98dc4eba6344ae7b216a1628aa08a54db6dea" {
		t.Fatalf("polyfill.js sha256 %s; update it only from @w3c/webmcp-polyfill's dist/polyfill.js", got)
	}
	p := Preload("TOP()")
	if strings.Count(p, polyfill) != 1 || strings.Contains(p, "/* polyfill.js */") {
		t.Fatal("the preload doesn't hold the polyfill in place of its marker")
	}
	if !strings.HasPrefix(p, "if (window === window.top) {\nTOP()\n}\n") {
		t.Fatal("Kero's own scripts don't run only in the top document")
	}
}
