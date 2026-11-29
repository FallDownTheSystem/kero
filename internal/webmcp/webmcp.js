;(() => {
	// WebMCP in a document of its own origin that has none, as the WebMCP
	// userscript (github.com/FallDownTheSystem/WebMCP) gives it: the official
	// polyfill, in every frame, so frames publish tools as the draft says.
	const install = () => {
		try {
			(function () {
/* polyfill.js */
			})();
		} catch { /* A realm that refuses it still lists adapter frames. */ }
	};
	if (isSecureContext && self.origin !== 'null' && !('modelContext' in document || 'modelContext' in navigator ||
		'ModelContext' in window || 'Tool' in window || 'ToolActivatedEvent' in window || 'ToolCancelEvent' in window)) {
		if (self.origin === location.origin) install();
		// A frame's first, empty document. A page of the same origin that the
		// frame goes on to keeps this window, and the preload doesn't run for
		// it: it gets WebMCP when it first asks, or once it has loaded. A
		// srcdoc document, whose location.origin is "null" too, gets it the
		// same way. A frame that stays about:blank, which its parent scripts,
		// keeps the getter and gets none: installing there would leave the
		// polyfill's listeners on a window a later page reuses.
		else if (location.origin === 'null' && window !== window.top) {
			const proto = Document.prototype;
			const later = () => {
				if (location.origin !== self.origin && location.href !== 'about:srcdoc' || Object.getOwnPropertyDescriptor(proto, 'modelContext')?.get !== get) return;
				delete proto.modelContext;
				install();
			};
			const get = function () {
				later();
				return Object.getOwnPropertyDescriptor(proto, 'modelContext')?.get === get ? undefined : this.modelContext;
			};
			Object.defineProperty(proto, 'modelContext', {configurable: true, enumerable: true, get});
			addEventListener('DOMContentLoaded', later);
		}
	}
	if (window !== window.top || !isSecureContext || self.origin === 'null' || '__keroWebMCP' in window) return;

	// The top document lists and calls its own tools and its frames', for
	// kero browser tools (internal/cli/browsertools.go).
	const MAX = 1024 * 1024;
	const valid = name => typeof name === 'string' && /^[\w.-]{1,128}$/.test(name);

	// A frame tool's name is <frame id>:<name>. The id stands for one frame
	// window at one origin, and is random: a name listed before the frame
	// navigated elsewhere, or before the top document did, finds nothing.
	const ids = new WeakMap(), used = new Set();
	function frameID(win, origin) {
		let byOrigin = ids.get(win);
		if (!byOrigin) ids.set(win, byOrigin = new Map());
		if (!byOrigin.has(origin)) {
			let id;
			do id = crypto.randomUUID().slice(0, 8); while (used.has(id));
			used.add(id);
			byOrigin.set(origin, id);
		}
		return byOrigin.get(origin);
	}

	// Frames that publish through the WebMCP repository's adapter
	// (example/frame-tools.js), which needs no allow="tools": each announces
	// itself, and gets a port sent to the origin of its iframe's src, never
	// to the origin it claims.
	const links = new Map(); // iframe → {win, origin, id, port, tools, pending}
	function owner(f) {
		try {
			return f.hasAttribute('srcdoc') || !f.getAttribute('src') || f.src === 'about:blank' ? location.origin : new URL(f.src).origin;
		} catch {
			return null;
		}
	}
	function drop(f) {
		const link = links.get(f);
		if (!link) return;
		links.delete(f);
		try { link.port.postMessage({type: 'stop'}); } catch {}
		link.port.close();
		for (const settle of link.pending.values()) settle(false, new Error('The frame is no longer available'));
	}
	function connect(f) {
		drop(f);
		const origin = owner(f), win = f.contentWindow;
		if (!origin || origin === 'null' || !win || (f.hasAttribute('sandbox') && !f.sandbox.contains('allow-same-origin'))) return;
		const {port1, port2} = new MessageChannel();
		const link = {win, origin, id: frameID(win, origin), port: port1, tools: new Map(), pending: new Map()};
		links.set(f, link);
		port1.onmessage = ({data}) => {
			if (data?.type === 'catalog' && Array.isArray(data.tools)) {
				link.tools.clear();
				for (const t of data.tools.slice(0, 256)) {
					if (!valid(t?.name) || typeof t.description !== 'string') continue;
					// Kept as plain JSON: nothing else reaches the CLI.
					let info;
					try {
						const json = JSON.stringify({name: t.name, description: t.description.slice(0, 4096), inputSchema: t.inputSchema});
						if (json.length >= MAX) continue;
						info = JSON.parse(json);
					} catch { continue; }
					if (typeof info.inputSchema !== 'object' || info.inputSchema === null || Array.isArray(info.inputSchema)) info.inputSchema = {type: 'object'};
					link.tools.set(t.name, info);
				}
			} else if (data?.type === 'result') {
				const settle = link.pending.get(data.id);
				if (typeof data.text === 'string' && data.text.length < MAX) settle?.(true, data.text);
				else settle?.(false, new Error("The frame's tool failed"));
			}
		};
		try {
			win.postMessage({type: 'webmcp:connect', version: 1}, origin, [port2]);
		} catch {
			drop(f);
		}
	}
	addEventListener('message', e => {
		if (!e.isTrusted || !e.source || e.data?.type !== 'webmcp:available' || e.data.version !== 1) return;
		for (const f of document.querySelectorAll('iframe')) {
			if (f.contentWindow !== e.source) continue;
			if (owner(f) === e.origin) connect(f);
			return;
		}
	}, true);
	// A frame that loads a document again starts over: what the last one
	// published is gone, and the new one, if it has the adapter, answers.
	document.addEventListener('load', e => { if (links.has(e.target)) connect(e.target); }, true);
	addEventListener('pagehide', () => { for (const f of [...links.keys()]) drop(f); });
	function ask(link, name, input, signal) {
		signal.throwIfAborted();
		if (link.pending.size >= 32) throw new Error('The frame is busy');
		return new Promise((resolve, reject) => {
			const id = crypto.randomUUID();
			const settle = (ok, value) => {
				link.pending.delete(id);
				signal.removeEventListener('abort', abort);
				(ok ? resolve : reject)(value);
			};
			const abort = () => settle(false, signal.reason);
			signal.addEventListener('abort', abort, {once: true});
			link.pending.set(id, settle);
			link.port.postMessage({type: 'call', id, name, arguments: input});
		});
	}

	// executeTool gives a result as JSON: a string prints as it is.
	const unquote = text => {
		try {
			const v = JSON.parse(text);
			if (typeof v === 'string') return v;
		} catch {}
		return text;
	};
	// The eval returns its value by value, which fails for the whole list
	// past some depth: the userscript's daemon allows 32.
	const shallow = (v, depth) => depth <= 32 && (v === null || typeof v !== 'object' || Object.values(v).every(c => shallow(c, depth + 1)));
	const loopback = h => h === 'localhost' || h.endsWith('.localhost') || h === '[::1]' || /^127\.\d{1,3}\.\d{1,3}\.\d{1,3}$/.test(h);

	// Every tool, by the name it is listed and called by, found again for
	// each call. Frame tools are bounded together, as the userscript bounds
	// its catalog: 256 tools and 1 MB of metadata, after the top document's.
	async function tools() {
		for (const [f, link] of links) if (!f.isConnected || f.contentWindow !== link.win) drop(f);
		const ctx = document.modelContext, own = [], framed = [];
		if (ctx?.getTools) {
			// Frames of other origins show tools they expose to this one.
			// The polyfill refuses an origin that isn't secure, and all with it.
			const origins = new Set();
			for (const f of document.querySelectorAll('iframe[src]')) {
				try {
					const url = new URL(f.src);
					if (url.origin !== 'null' && url.origin !== location.origin && (url.protocol === 'https:' || url.protocol === 'http:' && loopback(url.hostname))) origins.add(url.origin);
				} catch {}
			}
			let list;
			try {
				list = await ctx.getTools(origins.size ? {fromOrigins: [...origins]} : {});
			} catch (err) {
				if (!origins.size) throw err;
				list = await ctx.getTools();
			}
			for (const tool of list) {
				if (!tool.source || tool.origin === 'null' || !valid(tool.name)) continue;
				const mine = tool.source === window;
				const name = mine ? tool.name : frameID(tool.source, tool.origin) + ':' + tool.name;
				const {title, inputSchema, outputSchema, annotations, origin} = tool;
				const description = mine || typeof tool.description !== 'string' ? tool.description : tool.description.slice(0, 4096);
				(mine ? own : framed).push([name, {
					info: {name, title, description, inputSchema: inputSchema ?? undefined, outputSchema: outputSchema ?? undefined, annotations: annotations ?? undefined, origin},
					call: async (input, signal) => {
						if (!ctx.executeTool) throw new Error('WebMCP calls are unavailable on this page');
						return unquote(await ctx.executeTool(tool, input, {signal}));
					},
				}]);
			}
		} else if (!links.size) {
			throw new Error('WebMCP discovery is unavailable on this page');
		}
		for (const link of links.values()) {
			for (const [raw, t] of link.tools) {
				const name = link.id + ':' + raw;
				framed.push([name, {info: {...t, name, origin: link.origin}, call: (input, signal) => ask(link, raw, input, signal)}]);
			}
		}
		const found = new Map();
		for (const [name, tool] of own) if (!found.has(name)) found.set(name, tool);
		let size = 0;
		for (const [name, tool] of framed) {
			if (found.size >= 256) break;
			if (found.has(name)) continue;
			let bytes;
			try { bytes = JSON.stringify(tool.info).length; } catch { continue; }
			if (!shallow(tool.info, 0)) continue;
			if (size + bytes >= MAX) continue;
			size += bytes;
			found.set(name, tool);
		}
		return found;
	}
	async function list() {
		return Array.from((await tools()).values(), t => t.info);
	}
	async function call(name, input, timeout) {
		const signal = AbortSignal.timeout(timeout);
		const tool = (await tools()).get(name);
		if (!tool) throw new Error('No tool named ' + name + ' on this page');
		return await tool.call(JSON.parse(input), signal);
	}
	Object.defineProperty(window, '__keroWebMCP', {value: Object.freeze({list, call})});
})();
