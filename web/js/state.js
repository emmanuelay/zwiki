// Shared UI state. Modules read and update it directly; there's one page.

export const state = {
	// From /api/config
	config: { title: "", home: "", readOnly: false, hasTemplates: false, version: "" },
	// Sidebar tree, and every note in it as a flat list
	tree: null,
	notes: [],
	// Tag names with counts, most used first
	tags: [],

	// The open note (a Page from the API), or null for other views
	page: null,
	// Meta as edited in view mode (tag chips) before saving; null when unchanged
	metaDraft: null,
	editing: false,

	// When this tab last changed something itself, to skip echoes of
	// its own writes coming back over live updates
	lastWrite: 0,
};

export function currentPath() {
	return state.page ? state.page.path : "";
}

export function flattenTree(folder, out = []) {
	for (const n of folder.notes || []) out.push(n);
	for (const f of folder.folders || []) flattenTree(f, out);
	return out;
}

export function markWrite() {
	state.lastWrite = Date.now();
}

export function recentlyWritten() {
	return Date.now() - state.lastWrite < 1500;
}
