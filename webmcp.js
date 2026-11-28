;(() => {
	if (window !== window.top || !window.isSecureContext || 'modelContext' in document) return;

	// Registrations belong to the document, never to a pane, host or URL.
	const tools = new Map();
	const context = new EventTarget();
	context.registerTool = async ({name, title, description, inputSchema, outputSchema, annotations, execute}, {signal} = {}) => {
		if (typeof name !== 'string' || !name || typeof description !== 'string' || typeof execute !== 'function') {
			throw new TypeError('Expected a tool name, description and execute function');
		}
		signal?.throwIfAborted();
		if (tools.has(name)) throw new Error(`Tool already registered: ${name}`);
		const info = Object.freeze({...structuredClone({name, title, description, inputSchema, outputSchema, annotations}), source: window, origin: location.origin});
		signal?.addEventListener('abort', () => {
			tools.delete(name);
			context.dispatchEvent(new Event('toolchange'));
		}, {once: true});
		tools.set(name, {info, execute});
		context.dispatchEvent(new Event('toolchange'));
	};
	context.getTools = async () => Array.from(tools.values(), t => t.info);
	context.executeTool = async (tool, input = {}, {signal = new AbortController().signal} = {}) => {
		const entry = tools.get(tool.name);
		if (!entry || entry.info !== tool) throw new Error('Tool is no longer registered');
		signal.throwIfAborted();
		const result = await entry.execute(input, {signal});
		return typeof result === 'string' ? result : JSON.stringify(result);
	};
	Object.defineProperty(document, 'modelContext', {value: context, configurable: true});
})();
