// Thin client for zwiki's JSON API. Every function throws ApiError on failure.

export class ApiError extends Error {
	constructor(status, message, code) {
		super(message);
		this.status = status;
		this.code = code || "";
	}
}

// "/adr/ADR 1.md" -> "/adr/ADR%201.md"
export function encodePath(path) {
	return path.split("/").map(encodeURIComponent).join("/");
}

async function request(method, url, body) {
	const init = { method, headers: {} };
	if (body !== undefined) {
		init.headers["Content-Type"] = "application/json";
		init.body = JSON.stringify(body);
	}
	let response;
	try {
		response = await fetch(url, init);
	} catch (err) {
		throw new ApiError(0, "Could not reach the zwiki server");
	}
	if (response.status === 204) return null;
	const data = await response.json().catch(() => null);
	if (!response.ok) {
		throw new ApiError(response.status, (data && data.error) || `HTTP ${response.status}`, data && data.code);
	}
	return data;
}

export const api = {
	config: () => request("GET", "/api/config"),
	tree: () => request("GET", "/api/tree"),
	note: path => request("GET", "/api/notes" + encodePath(path)),
	save: (path, { content, meta, version }) => request("PUT", "/api/notes" + encodePath(path), { content, meta, version }),
	create: (path, template) => request("POST", "/api/notes", { path, template: template || "" }),
	remove: path => request("DELETE", "/api/notes" + encodePath(path)),
	move: (from, to) => request("POST", "/api/move", { from, to }),
	createFolder: path => request("POST", "/api/folders", { path }),
	removeFolder: path => request("DELETE", "/api/folders" + encodePath(path)),
	search: q => request("GET", "/api/search?q=" + encodeURIComponent(q)),
	tags: () => request("GET", "/api/tags"),
	templates: () => request("GET", "/api/templates"),
	brokenLinks: () => request("GET", "/api/links/broken"),

	// Mermaid source -> blob URL of the SVG. Throws ApiError with the
	// renderer's message when the diagram is invalid.
	async diagram(source, dark) {
		let response;
		try {
			response = await fetch("/api/diagram?theme=" + (dark ? "dark" : "light"), {
				method: "POST",
				headers: { "Content-Type": "text/plain; charset=utf-8" },
				body: source,
			});
		} catch (err) {
			throw new ApiError(0, "Could not reach the zwiki server");
		}
		if (!response.ok) {
			throw new ApiError(response.status, (await response.text()).trim() || `HTTP ${response.status}`);
		}
		return URL.createObjectURL(await response.blob());
	},
};
