// zwiki's browser UI. Each module owns one part of the page:
//   api       talking to the server
//   state     what's open
//   viewer    showing notes, links, outline, other views
//   editor    editing and saving
//   tags      the tag bar
//   tree      the sidebar
//   actions   new / rename / delete, right-click menu
//   search    the ⌘K panel
//   live      changes pushed from the server
//   theme     dark mode, outline and sidebar preferences
//   keys      keyboard shortcuts
//   dialog    in-app prompts and confirmations

import { api } from "./api.js";
import { state } from "./state.js";
import { $, show } from "./dom.js";
import { initTheme, onThemeChange } from "./theme.js";
import { initViewer, openNote, pathFromLocation, showMessage, showBrokenLinks } from "./viewer.js";
import { initEditor } from "./editor.js";
import { initTree, refreshTree } from "./tree.js";
import { initActions } from "./actions.js";
import { initSearch } from "./search.js";
import { initKeys } from "./keys.js";
import { connectLive } from "./live.js";
import { loadTags } from "./tags.js";
import { renderDiagrams } from "./diagrams.js";

async function start() {
	initTheme();
	onThemeChange(() => renderDiagrams($("#viewer")));
	initViewer();
	initEditor();
	initTree();
	initActions();
	initSearch();
	initKeys();
	$("#btn-broken").addEventListener("click", showBrokenLinks);

	try {
		state.config = await api.config();
	} catch (err) {
		showMessage("Can't reach zwiki", err.message);
		return;
	}
	const title = state.config.title || "zwiki";
	$(".app-title").textContent = title;
	document.title = title;
	document.documentElement.classList.toggle("read-only", state.config.readOnly);
	show($("#btn-new"), !state.config.readOnly);

	await Promise.all([refreshTree(), loadTags()]);
	connectLive();

	// Which note to open: the one in the address bar, the last one viewed,
	// the configured home, a root README, or the first note.
	const anchor = decodeURIComponent(location.hash.slice(1));
	const fromUrl = pathFromLocation();
	if (fromUrl) {
		await openNote(fromUrl, { replace: true, anchor });
		return;
	}
	const exists = p => p && state.notes.some(n => n.path === p);
	const candidates = [
		localStorage.getItem("currentNode"),
		state.config.home,
		state.notes.find(n => /^\/readme\.md$/i.test(n.path))?.path,
		state.notes.find(n => /^\/index\.md$/i.test(n.path))?.path,
		state.tree?.notes?.[0]?.path,
		state.notes[0]?.path,
	];
	const first = candidates.find(exists);
	if (first) {
		await openNote(first, { replace: true, anchor });
	} else {
		showMessage("No notes yet", state.config.readOnly
			? "This folder has no markdown notes."
			: "This folder has no markdown notes. Right-click the sidebar or press ⌥⌘N to create one.");
	}
}

start();
