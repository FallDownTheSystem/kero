// TestBrowserToolsFrames: the browser pane preload (internal/webmcp) in
// every frame of a headless Chrome, as WebView2 runs it, and kero browser
// tools' script in the top document. Origins: A http://localhost, the top;
// B and C http://127.0.0.1 on other ports, so their frames run out of
// process as in a real browser. frame-tools.js is the WebMCP repository's
// adapter (github.com/FallDownTheSystem/WebMCP, example/frame-tools.js,
// MIT), unchanged.
import assert from 'node:assert/strict';
import {spawn} from 'node:child_process';
import {mkdtemp, readFile, rm} from 'node:fs/promises';
import {createServer} from 'node:http';
import {tmpdir} from 'node:os';
import {join} from 'node:path';
import {setTimeout as delay} from 'node:timers/promises';

if (typeof WebSocket === 'undefined') {
	console.log('SKIP: this Node has no WebSocket');
	process.exit(0);
}
const cfg = JSON.parse(await new Promise(r => { let s = ''; process.stdin.on('data', d => s += d).on('end', () => r(s)); }));
const adapter = await readFile(new URL('frame-tools.js', import.meta.url), 'utf8');

// Pages. Each server knows its own origin; every page is HTML but the adapter.
const servers = [], origins = {};
const html = body => `<!doctype html><meta charset=utf-8>${body}`;
function page(self, url) {
	const q = url.searchParams, {A, B, C} = origins;
	switch (url.pathname) {
	case '/frame-tools.js': return {type: 'text/javascript', body: adapter};
	case '/redirect': return {status: 302, location: q.get('to')};
	case '/blank': return {body: html('<title>blank</title>')};
	case '/top': return {body: html(`<title>top</title><script>
		window.reg = new AbortController();
		document.modelContext.registerTool({name: 'top_echo', description: 'Echo the input', inputSchema: {type: 'object'}, annotations: {readOnlyHint: true},
			execute: a => { if (Object.getPrototypeOf(a) !== Object.prototype) throw Error('prototype'); return a; }}, {signal: reg.signal});
		document.modelContext.registerTool({name: 'top_plain', description: 'A plain string', execute: () => 'plain'});
		</script>
		<iframe id=same src="/same"></iframe>
		<iframe id=std allow="tools" src="${B}/std"></iframe>
		<iframe id=noallow src="${B}/std?tool=std_noallow"></iframe>
		<iframe id=noexpose allow="tools" src="${B}/std?tool=std_noexpose&expose=0"></iframe>
		<iframe id=one src="${B}/adapter?tool=count&label=one"></iframe>
		<iframe id=two src="${C}/adapter?tool=count&label=two"></iframe>
		<iframe id=wrong src="${B}/adapter?tool=wrong_parent&label=wrong&parent=${encodeURIComponent(C)}"></iframe>
		<iframe id=redir src="/redirect?to=${encodeURIComponent(`${B}/adapter?tool=redirected&label=redir`)}"></iframe>
		<iframe id=bad src="${B}/bad"></iframe>
		<iframe id=both allow="tools" src="${B}/both"></iframe>
		<iframe id=sandboxed sandbox="allow-scripts" src="${B}/probe"></iframe>
		<iframe srcdoc="<script>document.modelContext.registerTool({name: 'srcdoc_read', description: 'Srcdoc frame', execute: () => 'ran in ' + location.href})</script>"></iframe>
		<iframe sandbox="allow-scripts allow-same-origin" srcdoc="<script>document.modelContext.registerTool({name: 'srcdoc_sandboxed', description: 'Sandboxed srcdoc frame', execute: () => 'sandboxed in ' + location.href})</script>"></iframe>`)};
	// Nested: a tool two frames down, and an adapter whose parent is not the top.
	case '/same': return {body: html(`<script>
		document.modelContext.registerTool({name: 'same_read', description: 'Same-origin frame ' + 'd'.repeat(5000), execute: () => 'same:' + location.origin});
		</script><iframe src="/inner"></iframe><iframe src="${B}/adapter?tool=deep&label=deep&parent=${encodeURIComponent(self)}"></iframe>`)};
	case '/inner': return {body: html(`<script>
		document.modelContext.registerTool({name: 'inner_read', description: 'Nested frame', execute: () => 'inner:' + location.origin});
		</script>`)};
	case '/std': return {body: html(`<script>
		const q = new URLSearchParams(location.search);
		document.modelContext.registerTool({name: q.get('tool') || 'std_read', description: 'Standard frame tool', execute: () => 'std:' + location.origin},
			q.get('expose') === '0' ? {} : {exposedTo: [${JSON.stringify(A)}]}).then(() => window.registered = 'yes', e => window.registered = e.name);
		</script>`)};
	case '/both': return {body: html(`<script type=module>
		import {exposeFrameTools} from '/frame-tools.js';
		document.modelContext.registerTool({name: 'both_read', description: 'Both paths', execute: () => 'standard'}, {exposedTo: [${JSON.stringify(A)}]});
		exposeFrameTools({parentOrigin: ${JSON.stringify(A)}, tools: [{name: 'both_read', description: 'Both paths', execute: () => 'adapter'}]});
		</script>`)};
	case '/adapter': return {body: html(`<script type=module>
		addEventListener('message', e => { if (e.data?.type === 'webmcp:connect') window.connects = (window.connects || 0) + 1; }, true);
		window.calls = 0;
		import {exposeFrameTools} from '/frame-tools.js';
		const q = new URLSearchParams(location.search), label = q.get('label');
		exposeFrameTools({parentOrigin: q.get('parent') || ${JSON.stringify(A)}, tools: [{name: q.get('tool'), description: 'Count for ' + label,
			inputSchema: {type: 'object', properties: {}}, execute: () => { window.calls++; return label + ':' + location.origin; }}]});
		</script>`)};
	// An adapter that breaks the rules: only good, huge and silent are tools.
	case '/bad': return {body: html(`<script>
		addEventListener('message', e => {
			if (e.source !== parent || e.data?.type !== 'webmcp:connect') return;
			const port = e.ports[0];
			port.onmessage = ({data}) => {
				if (data?.name === 'good') port.postMessage({type: 'result', id: data.id, text: 'good'});
				if (data?.name === 'huge') port.postMessage({type: 'result', id: data.id, text: 'x'.repeat(1024 * 1024)});
			};
			port.postMessage({type: 'catalog', tools: [{name: 'good', description: 'ok'}, {name: 'a:b', description: 'colon'}, {name: 'x y', description: 'space'},
				{name: 'nodesc', description: 5}, 'junk', null,
				{name: 'schema_str', description: 'String schema', inputSchema: 'not an object'}, {name: 'schema_arr', description: 'Array schema', inputSchema: [1, 2]},
				{name: 'schema_map', description: 'Map schema', inputSchema: new Map([[1, 2]])},
				{name: 'deep', description: 'Nests 300 deep', inputSchema: Array.from({length: 300}).reduce(v => ({type: 'object', properties: {x: v}}), {type: 'string'})}, {name: 'huge', description: 'Too big a result'}, {name: 'silent', description: 'Never answers'}]});
		});
		parent.postMessage({type: 'webmcp:available', version: 1}, ${JSON.stringify(A)});
		</script>`)};
	case '/probe': return {body: html('<title>probe</title>')};
	// Many tools, each with a schema of pad bytes.
	case '/flood': return {body: html(`<script type=module>
		import {exposeFrameTools} from '/frame-tools.js';
		const q = new URLSearchParams(location.search), pad = 'x'.repeat(+q.get('pad'));
		exposeFrameTools({parentOrigin: ${JSON.stringify(A)}, tools: Array.from({length: +q.get('n')}, (_, i) => ({name: 'flood_' + i, description: 'Flood',
			inputSchema: {type: 'object', description: pad}, execute: () => String(i)}))});
		</script>`)};
	}
	return {status: 404, body: ''};
}
async function serve(host, name) {
	const server = createServer((req, res) => {
		const p = page(origins[name], new URL(req.url, origins[name]));
		res.writeHead(p.status || 200, {'Content-Type': p.type || 'text/html', ...(p.location ? {Location: p.location} : {})}).end(p.body);
	});
	servers.push(server);
	await new Promise(r => server.listen(0, '127.0.0.1', r));
	origins[name] = `http://${host}:${server.address().port}`;
}
await serve('localhost', 'A');
await serve('127.0.0.1', 'B');
await serve('127.0.0.1', 'C');
const {A, B, C} = origins;

// Chrome, over the DevTools Protocol, every frame target set up as the top's.
const dir = await mkdtemp(join(tmpdir(), 'kero-webmcp-'));
const chrome = spawn(cfg.chrome, ['--headless=new', '--no-sandbox', '--disable-gpu', '--no-first-run', '--no-default-browser-check',
	`--user-data-dir=${dir}`, '--remote-debugging-port=0', '--host-resolver-rules=MAP insecure.test 127.0.0.1', 'about:blank'], {stdio: ['ignore', 'ignore', 'pipe']});
let ws, seq = 0;
const replies = new Map(), contexts = new Map(), issues = [];
try {
	const endpoint = await new Promise((resolve, reject) => {
		let err = '';
		chrome.stderr.on('data', d => { err += d; const m = /DevTools listening on (ws:\S+)/.exec(err); if (m) resolve(m[1]); });
		chrome.on('exit', code => reject(new Error(`Chrome exited ${code}: ${err}`)));
	});
	ws = new WebSocket(endpoint);
	await new Promise((r, j) => { ws.onopen = r; ws.onerror = j; });
	const send = (method, params = {}, sessionId) => new Promise((resolve, reject) => {
		const id = ++seq;
		replies.set(id, {resolve, reject, method});
		ws.send(JSON.stringify({id, method, params, sessionId}));
	});
	const setup = (s, before = []) => Promise.all([
		send('Runtime.enable', {}, s), send('Page.enable', {}, s),
		...[...before, cfg.preload].map(source => send('Page.addScriptToEvaluateOnNewDocument', {source}, s)),
		send('Target.setAutoAttach', {autoAttach: true, waitForDebuggerOnStart: true, flatten: true}, s),
	]);
	ws.onmessage = async ({data}) => {
		const m = JSON.parse(data);
		if (m.id) {
			const r = replies.get(m.id);
			replies.delete(m.id);
			m.error ? r.reject(new Error(`${r.method}: ${m.error.message}`)) : r.resolve(m.result);
			return;
		}
		const s = m.sessionId, p = m.params;
		// Frames attached by setAutoAttach; open sets up the pages it attaches.
		if (m.method === 'Target.attachedToTarget' && s) {
			try { await setup(p.sessionId); } catch {}
			send('Runtime.runIfWaitingForDebugger', {}, p.sessionId).catch(() => {});
		} else if (m.method === 'Runtime.executionContextCreated' && p.context.auxData?.isDefault) {
			contexts.set(`${s}:${p.context.id}`, {s, id: p.context.id});
		} else if (m.method === 'Runtime.executionContextDestroyed') {
			contexts.delete(`${s}:${p.executionContextId}`);
		} else if (m.method === 'Runtime.executionContextsCleared') {
			for (const [k, c] of contexts) if (c.s === s) contexts.delete(k);
		} else if (m.method === 'Runtime.exceptionThrown') {
			issues.push(`${p.exceptionDetails.url}: ${p.exceptionDetails.exception?.description || p.exceptionDetails.text}`);
		}
	};
	async function open(url, before) {
		const {targetId} = await send('Target.createTarget', {url: 'about:blank'});
		const {sessionId} = await send('Target.attachToTarget', {targetId, flatten: true});
		await setup(sessionId, before);
		await send('Page.navigate', {url}, sessionId);
		return sessionId;
	}
	const evaluate = async (s, expression, contextId) => {
		const r = await send('Runtime.evaluate', {expression, awaitPromise: true, returnByValue: true, ...(contextId ? {contextId} : {})}, s);
		if (r.exceptionDetails) throw new Error(r.exceptionDetails.exception?.description || r.exceptionDetails.text);
		return r.result.value;
	};
	// In the frame whose address passes match.
	async function inFrame(match, expression) {
		for (const c of contexts.values()) {
			let href;
			try { href = await evaluate(c.s, 'location.href', c.id); } catch { continue; }
			if (match(href)) return evaluate(c.s, expression, c.id);
		}
		throw new Error('No frame matched');
	}
	async function until(what, check, ms = 10000) {
		let last;
		for (const end = Date.now() + ms; Date.now() < end; await delay(100)) {
			try { if ((last = await check())) return last; } catch (err) { last = err; }
		}
		throw new Error(`Timed out waiting for ${what}: ${last?.stack || JSON.stringify(last)}`);
	}

	// kero browser tools, as browserToolsScript makes it.
	const script = (name = '', input = '{}', origin = '', timeout = 10000) => `(${cfg.toolsJS})(${JSON.stringify([name, input, origin, timeout])})`;
	assert.equal(script(), cfg.listScript);
	const top = await open(`${A}/top`);
	const list = () => evaluate(top, script());
	const call = (name, input, origin, timeout) => evaluate(top, script(name, input, origin, timeout));
	const named = (tools, raw) => tools.filter(t => t.name.endsWith(':' + raw));

	// Every published tool, by the paths that may list it.
	const expected = ['top_echo', 'top_plain', 'same_read', 'inner_read', 'std_read', 'count', 'count', 'good', 'huge', 'silent', 'schema_str', 'schema_arr', 'schema_map', 'both_read', 'srcdoc_read', 'srcdoc_sandboxed'];
	let seen;
	let tools = await until('the frames\' tools', async () => {
		const t = seen = await list();
		return expected.every(raw => t.filter(x => x.name === raw || x.name.endsWith(':' + raw)).length >= expected.filter(e => e === raw).length) && t;
	}).catch(err => { throw new Error(`${err.message}; listed ${JSON.stringify(seen?.map(t => [t.name, t.origin]))}`); });
	const raws = tools.map(t => t.name.replace(/^[^:]*:/, '')).sort();
	assert.deepEqual(raws, [...expected].sort(), 'only published, valid tools are listed');

	// The top document's own: bare names, as before.
	const echo = tools.find(t => t.name === 'top_echo');
	assert.equal(echo.origin, A);
	assert.equal(echo.source, undefined);
	assert.deepEqual(echo.inputSchema, {type: 'object'});
	assert.equal(echo.annotations.readOnlyHint, true);
	assert.equal(await call('top_plain'), 'plain', 'a string result prints without quotes');
	const echoed = JSON.parse(await call('top_echo', '{"__proto__":"data","text":"\\"\\\\\\n"}'));
	assert.ok(Object.hasOwn(echoed, '__proto__'));
	assert.deepEqual(echoed, JSON.parse('{"__proto__":"data","text":"\\"\\\\\\n"}'));

	// Frame tools: <frame id>:<name>, with the frame's origin, run in the frame.
	for (const t of tools) if (t.name !== 'top_echo' && t.name !== 'top_plain') assert.match(t.name, /^[0-9a-f]{8}:[\w.-]+$/);
	const [same] = named(tools, 'same_read'), [inner] = named(tools, 'inner_read'), [std] = named(tools, 'std_read');
	assert.equal(same.origin, A);
	assert.equal(same.description.length, 4096, 'a standard frame tool\'s description is cut');
	for (const raw of ['srcdoc_read', 'srcdoc_sandboxed']) {
		const [t] = named(tools, raw);
		assert.equal(t.origin, A);
		assert.match(await call(t.name), /in about:srcdoc$/, raw);
	}
	for (const raw of ['schema_str', 'schema_arr', 'schema_map']) assert.deepEqual(named(tools, raw)[0].inputSchema, raw === 'schema_map' ? {} : {type: 'object'}, raw);
	assert.equal(await call(same.name), 'same:' + A);
	assert.equal(inner.origin, A);
	assert.equal(await call(inner.name), 'inner:' + A, 'a nested frame\'s standard tool');
	assert.notEqual(inner.name.split(':')[0], same.name.split(':')[0]);
	assert.equal(std.origin, B);
	assert.equal(await call(std.name), 'std:' + B);
	assert.equal(await until('std_noallow', () => inFrame(h => h.includes('std_noallow'), 'window.registered')), 'NotAllowedError');
	assert.equal(await until('std_noexpose', () => inFrame(h => h.includes('std_noexpose'), 'window.registered')), 'yes');

	// Adapter frames: two with one name stay apart.
	const counts = named(tools, 'count');
	assert.deepEqual(counts.map(t => t.origin).sort(), [B, C].sort());
	const [one, two] = [B, C].map(o => counts.find(t => t.origin === o));
	assert.equal(await call(one.name), 'one:' + B);
	assert.equal(await call(two.name), 'two:' + C);
	assert.equal(await inFrame(h => h.includes('label=redir'), 'window.connects ?? 0'), 0, 'a redirected frame never gets a port');
	assert.equal(await inFrame(h => h.includes('label=wrong'), 'window.connects ?? 0'), 0, 'an adapter that names another parent is never asked');
	assert.ok(await inFrame(h => h.includes('label=one'), 'window.connects') >= 1);
	assert.equal(await inFrame(h => h.includes('label=deep'), 'window.connects ?? 0'), 0, 'only the top document\'s own frames');
	const [both] = named(tools, 'both_read');
	assert.equal(await call(both.name), 'standard', 'a tool on both paths is listed once, the standard one');

	// A rule-breaking frame: the rest of its catalog stands.
	const [good] = named(tools, 'good'), [huge] = named(tools, 'huge'), [silent] = named(tools, 'silent');
	assert.equal(named(tools, 'deep').length, 0, 'a schema too deep to return is left out');
	assert.equal(await call(good.name), 'good');
	await assert.rejects(call(huge.name), /frame's tool failed/);
	const started = Date.now();
	await assert.rejects(call(silent.name, '{}', '', 300), /TimeoutError|timed out/);
	assert.ok(Date.now() - started < 3000);
	await assert.rejects(call('a:b'), /No tool named/);

	// --origin refuses before any frame hears of the call.
	const before = await inFrame(h => h.includes('label=one'), 'calls');
	await assert.rejects(call(one.name, '{}', 'http://other.test'), /origin changed/);
	assert.equal(await inFrame(h => h.includes('label=one'), 'calls'), before);
	assert.equal(await call(one.name, '{}', A), 'one:' + B);

	// Only the top document has the host and Kero's own scripts.
	assert.deepEqual(await evaluate(top, '[typeof __keroWebMCP, typeof kero, typeof __keroConsole]'), ['object', 'object', 'object']);
	for (const match of [h => h.endsWith('/same'), h => h.includes('label=one'), h => h.endsWith('/probe')]) {
		assert.deepEqual(await inFrame(match, '[typeof __keroWebMCP, typeof kero, typeof __keroConsole]'), ['undefined', 'undefined', 'undefined']);
	}
	assert.equal(await inFrame(h => h.endsWith('/probe'), 'origin'), 'null');

	// Unregistering removes a top-level tool.
	await evaluate(top, 'reg.abort()');
	await until('top_echo to go', async () => !(await list()).some(t => t.name === 'top_echo'));
	await assert.rejects(call('top_echo'), /No tool named/);

	// A frame sent to another origin with the same tool: the old name is gone.
	await evaluate(top, `document.getElementById('one').src = ${JSON.stringify(`${C}/adapter?tool=count&label=moved`)}`);
	const moved = await until('the moved frame', async () => named(await list(), 'count').find(t => t.origin === C && t.name !== two.name) || false);
	await assert.rejects(call(one.name), /No tool named/);
	assert.equal(await call(moved.name), 'moved:' + C);
	// A frame that navigates itself away from its src origin: never reconnected.
	await inFrame(h => h.includes('label=two'), `location.href = ${JSON.stringify(`${B}/adapter?tool=count&label=strayed`)}`);
	await until('the strayed frame\'s tools to go', async () => !(await list()).some(t => t.name === two.name));
	await delay(500);
	assert.ok(!(await list()).some(t => t.origin === B && t.name.endsWith(':count')));
	assert.equal(await inFrame(h => h.includes('label=strayed'), 'window.connects ?? 0'), 0);
	// Removed frames take their tools.
	await evaluate(top, `document.getElementById('std').remove(); document.getElementById('bad').remove()`);
	tools = await list();
	for (const gone of [std, good, silent]) assert.ok(!tools.some(t => t.name === gone.name), gone.name);
	await assert.rejects(call(std.name), /No tool named/);
	// Frames added later, either way.
	await evaluate(top, `for (const [src, allow] of [[${JSON.stringify(`${B}/adapter?tool=late&label=late`)}], [${JSON.stringify(`${C}/std?tool=late_std`)}, 'tools']]) {
		const f = document.createElement('iframe'); if (allow) f.allow = allow; f.src = src; document.body.append(f); }`);
	const late = await until('the added frames', async () => { const t = await list(); return named(t, 'late')[0] && named(t, 'late_std')[0] && t; });
	const [lateTool] = named(late, 'late'), [lateStd] = named(late, 'late_std');
	assert.equal(await call(lateTool.name), 'late:' + B);
	assert.equal(lateStd.origin, C);
	assert.equal(await call(lateStd.name), 'std:' + C);

	// One frame can't flood the list: 256 tools at most, frame metadata
	// under 1 MB, the top document's and earlier frames' tools kept.
	const kept = [named(late, 'same_read')[0].name, lateTool.name];
	await evaluate(top, `const f = document.createElement('iframe'); f.id = 'flood'; f.src = ${JSON.stringify(`${C}/flood?n=256&pad=0`)}; document.body.append(f);`);
	let flooded = await until('the small flood', async () => { const t = await list(); return named(t, 'flood_0')[0] && t; });
	assert.equal(flooded.length, 256);
	for (const name of ['top_plain', ...kept]) assert.ok(flooded.some(t => t.name === name), name);
	await evaluate(top, `document.getElementById('flood').src = ${JSON.stringify(`${C}/flood?n=256&pad=6000`)}`);
	// Same frame, same origin: same id, a new catalog.
	flooded = await until('the big flood', async () => { const t = await list(); return named(t, 'flood_0')[0] && t.length < 256 && t; });
	const floods = flooded.filter(t => /:flood_\d+$/.test(t.name));
	assert.ok(floods.length > 0 && floods.length < 200, `${floods.length} big flood tools`);
	assert.ok(JSON.stringify(flooded.filter(t => t.name.includes(':'))).length < 1024 * 1024);
	for (const name of ['top_plain', ...kept]) assert.ok(flooded.some(t => t.name === name), name);
	await evaluate(top, `document.getElementById('flood').remove()`);

	// A new top document: no old frame name resolves.
	await send('Page.reload', {}, top);
	const after = await until('the reloaded page', async () => { const t = await list(); return named(t, 'count').length === 2 && t; });
	assert.ok(!after.some(t => [same.name, inner.name, moved.name, lateTool.name, both.name].includes(t.name)));
	for (const old of [same, moved, both]) await assert.rejects(call(old.name), /No tool named/);

	// A page that isn't secure has none of it.
	const insecure = await open(`http://insecure.test:${new URL(A).port}/blank`);
	await until('the insecure page', async () => (await evaluate(insecure, 'document.readyState')) === 'complete');
	assert.equal(await evaluate(insecure, 'typeof __keroWebMCP'), 'undefined');
	await assert.rejects(evaluate(insecure, script()), /unavailable/);

	// A browser's own WebMCP stays, and a top-level name can't pose as a frame's.
	const native = await open(`${A}/blank`, [`Object.defineProperty(Document.prototype, 'modelContext', {configurable: true, enumerable: true, get() {
		return window.fakeNative ??= {getTools: async () => [{name: 'native', description: 'n', source: window, origin: location.origin},
			{name: 'abcd1234:spoof', description: 's', source: window, origin: location.origin}], executeTool: async t => JSON.stringify(t.name)};
	}});`]);
	const nativeTools = await until('the native page', async () => evaluate(native, script()));
	assert.deepEqual(nativeTools.map(t => t.name), ['native']);
	assert.equal(await evaluate(native, script('native')), 'native');

	assert.deepEqual(issues, [], 'no frame threw');
	console.log('PASS');
} finally {
	ws?.close();
	chrome.kill();
	await new Promise(r => chrome.exitCode !== null || chrome.signalCode !== null ? r() : chrome.on('exit', r));
	for (const s of servers) s.close();
	// Chrome's helpers may still be writing to its profile.
	await rm(dir, {recursive: true, force: true, maxRetries: 10, retryDelay: 200});
}
