package cli

import (
	"os/exec"
	"strings"
	"testing"
)

func TestBrowserToolsArguments(t *testing.T) {
	for _, args := range [][]string{nil, {"list", "x"}, {"call"}, {"call", ""}, {"call", "x", "{"}, {"call", "x", "null"}, {"call", "x", "[]"}, {"call", "x", "{}", "[]"}} {
		if _, err := browserToolsScript(args, nil, strings.NewReader(""), "", 0); err == nil {
			t.Errorf("accepted %q", args)
		}
	}
}

func TestBrowserToolsDocument(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	script := func(args ...string) string {
		t.Helper()
		s, err := browserToolsScript(args, nil, strings.NewReader(`{"__proto__":"data","text":"\"\\\n"}`), "https://example.test", 1000)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	js := `const assert = require('node:assert/strict');
const preload = require('node:fs').readFileSync('../../webmcp.js', 'utf8');
global.window = global; global.top = window; global.location = {origin:'https://example.test'};
global.document = {}; global.isSecureContext = false;
eval(preload); assert.equal(document.modelContext, undefined);
global.isSecureContext = true; global.top = {}; eval(preload); assert.equal(document.modelContext, undefined);
global.top = window;
(async () => {
  eval(preload); const ctx = document.modelContext;
  const registration = new AbortController();
  const def = {name:'read', description:'read state', inputSchema:{type:'object'}, annotations:{readOnlyHint:true},
    execute: async a => {assert.equal(Object.getPrototypeOf(a), Object.prototype); return a;}};
  assert.deepEqual(await ` + script("list") + `, []);
  await ctx.registerTool(def, {signal:registration.signal});
  await assert.rejects(ctx.registerTool(def));
  const [tool] = await ctx.getTools();
  const [listed] = await ` + script("list") + `; assert.equal(listed.name, 'read'); assert.equal(listed.source, undefined);
  assert.deepEqual(listed.inputSchema,def.inputSchema); assert.equal(listed.annotations.readOnlyHint,true);
  const result = JSON.parse(await ` + script("call", "read", "-") + `); assert.ok(Object.hasOwn(result,'__proto__')); assert.equal(result.__proto__,'data');
  registration.abort(); await ctx.registerTool(def);
  await assert.rejects(ctx.executeTool(tool,{}));
  await assert.rejects(` + script("call", "missing") + `, /No tool named/);
  global.document = {}; eval(preload); assert.deepEqual(await ` + script("list") + `, []);
  const native = {getTools:async()=>[{name:'other-frame',source:{}},{name:'native',source:window}],executeTool:async(t)=>t.name};
  global.document = {modelContext:native}; eval(preload); assert.equal(document.modelContext,native);
  assert.deepEqual((await ` + script("list") + `).map(t=>t.name),['native']);
  assert.equal(await ` + script("call", "native") + `,'native');
  location.origin = 'https://another.test';
  await assert.rejects(` + script("call", "native") + `, /origin changed/);
  location.origin = 'https://example.test';
  await assert.rejects(` + script("call", "other-frame") + `, /No tool named/);
})().catch(e=>{console.error(e);process.exitCode=1});`
	cmd := exec.Command(node, "-")
	cmd.Stdin = strings.NewReader(js)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}
