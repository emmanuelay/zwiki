// The sidebar tree: folders and notes, keyboard navigation (Tab, arrows,
// Enter), and the right-click menu.

import { api } from "./api.js";
import { state, flattenTree } from "./state.js";
import { $, $$, el } from "./dom.js";
import { openNote } from "./viewer.js";
import { contextMenu } from "./actions.js";

export async function refreshTree() {
	let tree;
	try {
		tree = await api.tree();
	} catch (err) {
		console.warn("could not load the tree", err);
		return;
	}
	state.tree = tree;
	state.notes = flattenTree(tree);

	const open = new Set($$("#tree input[type=checkbox]:checked").map(cb => cb.dataset.path));
	const focused = document.activeElement?.closest("#tree") ? document.activeElement.dataset.path : null;

	const root = $("#tree");
	root.replaceChildren(folderList(tree, open));
	if (state.page) revealInTree(state.page.path, { scroll: false });
	if (focused) $(`#tree [data-path="${CSS.escape(focused)}"]`)?.focus();
}

function folderList(folder, open) {
	return el("ul", { role: "group" },
		folder.folders.map(f => folderItem(f, open)),
		folder.notes.map(noteItem),
	);
}

function folderItem(folder, open) {
	const checkbox = el("input", { type: "checkbox", tabIndex: -1, dataset: { path: folder.path } });
	checkbox.checked = open.has(folder.path);
	const label = el("label", {
		tabIndex: 0, role: "treeitem", "aria-expanded": String(checkbox.checked), dataset: { path: folder.path, folder: "" },
		// No htmlFor, so a right-click doesn't toggle the folder
		onclick: e => { e.preventDefault(); setFolderOpen(checkbox, !checkbox.checked); },
		oncontextmenu: e => { e.preventDefault(); e.stopPropagation(); contextMenu(e, "folder", folder.path, folder); },
	}, el("span", { className: "folder-icon" }), folder.name);
	return el("li", {}, checkbox, label, folderList(folder, open));
}

function noteItem(note) {
	return el("li", {}, el("span", {
		tabIndex: 0, role: "treeitem", title: note.title, dataset: { path: note.path },
		onclick: () => openNote(note.path),
		oncontextmenu: e => { e.preventDefault(); e.stopPropagation(); contextMenu(e, "note", note.path); },
	}, note.label));
}

export function setFolderOpen(checkbox, open) {
	checkbox.checked = open;
	checkbox.nextElementSibling?.setAttribute("aria-expanded", String(open));
}

// Marks the note as current and opens the folders it's in.
export function revealInTree(path, { scroll = true } = {}) {
	$$("#tree li > span.active").forEach(s => s.classList.remove("active"));
	if (!path) return;
	const span = $(`#tree li > span[data-path="${CSS.escape(path)}"]`);
	if (!span) return;
	span.classList.add("active");
	for (let li = span.closest("li")?.parentElement?.closest("li"); li; li = li.parentElement?.closest("li")) {
		const cb = li.querySelector(":scope > input[type=checkbox]");
		if (cb) setFolderOpen(cb, true);
	}
	if (scroll) span.scrollIntoView({ block: "nearest" });
}

// Tab/Shift+Tab move through visible rows; Enter or Space opens a note or
// toggles a folder; arrows work like a Finder sidebar.
function onKeydown(e) {
	const row = e.target.closest("li > label, li > span[data-path]");
	if (!row || e.metaKey || e.ctrlKey || e.altKey) return;
	const isFolder = row.tagName === "LABEL";
	const checkbox = isFolder ? row.previousElementSibling : null;
	const visibleRows = () => $$("#tree li > label, #tree li > span[data-path]").filter(r => r.offsetParent !== null);

	switch (e.key) {
	case "Enter":
	case " ":
		e.preventDefault();
		row.click();
		break;
	case "ArrowDown":
	case "ArrowUp": {
		e.preventDefault();
		const rows = visibleRows();
		rows[rows.indexOf(row) + (e.key === "ArrowDown" ? 1 : -1)]?.focus();
		break;
	}
	case "ArrowRight":
		if (!isFolder) break;
		e.preventDefault();
		if (!checkbox.checked) setFolderOpen(checkbox, true);
		else row.parentElement.querySelector(":scope > ul > li > label, :scope > ul > li > span")?.focus();
		break;
	case "ArrowLeft":
		e.preventDefault();
		if (isFolder && checkbox.checked) setFolderOpen(checkbox, false);
		else row.parentElement.parentElement.closest("li")?.querySelector(":scope > label")?.focus();
		break;
	}
}

export function initTree() {
	const tree = $("#tree");
	tree.setAttribute("role", "tree");
	tree.addEventListener("keydown", onKeydown);
	// Right-click on empty space: create at the root
	$("#toc").addEventListener("contextmenu", e => {
		if (e.target.closest("#tree li")) return;
		e.preventDefault();
		contextMenu(e, "root", "");
	});
}
