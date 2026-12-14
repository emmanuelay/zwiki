// Live updates from the server (server-sent events): notes and folders
// changed on disk, images changed, or zwiki restarted.

import { state, recentlyWritten, currentPath } from "./state.js";
import { $$ } from "./dom.js";
import { api } from "./api.js";
import { openNote, showNotice, showMessage } from "./viewer.js";
import { hasUnsavedChanges, editorText } from "./editor.js";
import { clearLinkCache } from "./linking.js";
import { refreshTree } from "./tree.js";
import { loadTags } from "./tags.js";

let bootId = null;
let pending = new Set();
let timer = null;

export function connectLive() {
	const source = new EventSource("/api/events");

	// Sent on every (re)connect. A different id means zwiki restarted
	// (perhaps rebuilt), so reload to pick up the new UI.
	source.addEventListener("hello", e => {
		const { boot } = JSON.parse(e.data);
		if (bootId && boot !== bootId) {
			if (hasUnsavedChanges()) {
				showNotice("zwiki was restarted. Reload to get the latest version (your unsaved edits would be lost).",
					"Reload page", () => location.reload());
			} else {
				location.reload();
			}
		}
		bootId = boot;
	});

	source.addEventListener("tree-changed", e => {
		paths(e).forEach(p => pending.add(p));
		clearTimeout(timer);
		timer = setTimeout(() => {
			const changed = pending;
			pending = new Set();
			onNotesChanged(changed);
		}, 200);
	});

	source.addEventListener("assets-changed", e => refreshAssets(paths(e)));
}

function paths(e) {
	try {
		const data = JSON.parse(e.data);
		return Array.isArray(data.paths) ? data.paths : [];
	} catch (_) {
		return [];
	}
}

async function onNotesChanged(changed) {
	clearLinkCache();
	// This tab's own writes have already updated everything
	if (recentlyWritten()) return;
	await refreshTree();
	loadTags();

	const path = currentPath();
	if (!path || !changed.has(path)) return;

	if (!state.notes.some(n => n.path === path)) {
		if (!state.editing) showMessage("Note removed", "The note you were viewing was removed or renamed.");
		else showNotice("This note was removed or renamed on disk. Your edits are still here.", "Copy text", () =>
			navigator.clipboard?.writeText(editorText()));
		return;
	}

	let page;
	try {
		page = await api.note(path);
	} catch (_) {
		return;
	}
	if (page.version === state.page?.version || currentPath() !== path) return;

	if (state.editing || state.metaDraft) {
		showNotice("This note was changed outside zwiki.",
			hasUnsavedChanges() ? "Discard my edits and reload" : "Reload",
			() => openNote(path, { push: false, force: true }));
		return;
	}
	await openNote(path, { push: false, keepScroll: true, force: true });
}

// Images and other embedded files changed: reload just those elements.
function refreshAssets(changed) {
	if (changed.length === 0) return;
	const set = new Set(changed);
	const stamp = Date.now();
	$$("#viewer img[src], #viewer source[src], #viewer video[src], #viewer audio[src]").forEach(node => {
		let url;
		try { url = new URL(node.getAttribute("src"), location.href); } catch (_) { return; }
		if (url.origin !== location.origin) return;
		let p = url.pathname;
		try { p = decodeURIComponent(p); } catch (_) {}
		if (!set.has(p)) return;
		url.searchParams.set("v", stamp);
		node.setAttribute("src", url.pathname + url.search + url.hash);
	});
}
