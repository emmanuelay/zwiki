// Creating, renaming, moving and deleting notes and folders, and the
// right-click menu that offers them.

import { api } from "./api.js";
import { state, markWrite } from "./state.js";
import { $, el, show, noteName, parentFolder, toast } from "./dom.js";
import { relativeLink, escapeLinkPath, findNote } from "./linking.js";
import { ask, confirmAction, tell, choose } from "./dialog.js";
import { openNote, showMessage, showNotice } from "./viewer.js";
import { refreshTree } from "./tree.js";
import { loadTags } from "./tags.js";

async function after() {
	markWrite();
	await refreshTree();
	loadTags();
}

// Creates a note at path ("/adr/ADR 3" or "/adr/ADR 3.md") and opens it.
// Offers templates when the wiki has some.
export async function createNoteNamed(path, { confirmFirst = false } = {}) {
	if (confirmFirst && !(await confirmAction(`Create “${noteName(path)}”?`, `There's no note called “${noteName(path)}” yet.`, { ok: "Create" }))) {
		return;
	}
	const template = await pickTemplate();
	if (template === undefined) return;
	try {
		markWrite();
		const { path: created } = await api.create(path, template);
		await after();
		await openNote(created, { force: true });
	} catch (err) {
		await tell("Couldn't create the note", err.message);
	}
}

// Resolves to a template path, "" for a blank note, or undefined if cancelled.
async function pickTemplate() {
	if (!state.config.hasTemplates) return "";
	let templates = [];
	try {
		templates = await api.templates();
	} catch (_) {}
	if (templates.length === 0) return "";
	const choice = await choose("Start from a template?", "", [
		{ label: "Cancel", value: undefined },
		...templates.map(t => ({ label: t.title, value: t.path })),
		{ label: "Blank note", value: "", default: true, className: "btn-primary" },
	]);
	return choice === null ? undefined : choice;
}

export async function newNote(folder) {
	const name = await ask("New note", { placeholder: "Name", ok: "Create" });
	if (!name) return;
	await createNoteNamed((folder || "") + "/" + name);
}

async function newFolder(folder) {
	const name = await ask("New folder", { placeholder: "Name", ok: "Create" });
	if (!name) return;
	try {
		markWrite();
		await api.createFolder((folder || "") + "/" + name);
		await after();
	} catch (err) {
		await tell("Couldn't create the folder", err.message);
	}
}

async function rename(path, isFolder) {
	const current = isFolder ? path.split("/").pop() : noteName(path);
	const name = await ask(isFolder ? "Rename folder" : "Rename note", { value: current, ok: "Rename" });
	if (!name || name === current) return;
	const to = parentFolder(path) + "/" + name;
	try {
		markWrite();
		const { path: moved, updated = [] } = await api.move(path, to);
		await after();
		const open = state.page?.path;
		if (open === path) {
			await openNote(moved, { force: true });
		} else if (isFolder && open?.startsWith(path + "/")) {
			await openNote(moved + open.slice(path.length), { force: true });
		} else if (open && updated.includes(open)) {
			// Links in the open note were rewritten on disk
			if (!state.editing) await openNote(open, { push: false, force: true, keepScroll: true });
			else showNotice("Renaming updated links in this note on disk. Your edits are still here; saving will ask what to keep.", "Discard my edits and reload", () => openNote(open, { push: false, force: true }));
		}
		const others = updated.filter(p => p !== moved && !p.startsWith(moved + "/"));
		if (others.length) toast(`Updated links in ${others.length} ${others.length === 1 ? "note" : "notes"}`);
	} catch (err) {
		await tell("Couldn't rename", err.message);
	}
}

// A markdown link to the note at path, relative to the open note (or from
// the wiki root when none is open).
function linkTo(path) {
	const title = findNote(path)?.title || noteName(path);
	const rel = state.page ? relativeLink(state.page.path, path) : path.slice(1);
	return `[${title}](${escapeLinkPath(rel)})`;
}

function countNotes(folder) {
	return (folder?.notes || []).length + (folder?.folders || []).reduce((n, f) => n + countNotes(f), 0);
}

async function remove(path, isFolder, folder) {
	let message = `“${isFolder ? path.split("/").pop() : noteName(path)}” will be deleted from disk.`;
	if (isFolder) {
		const n = countNotes(folder);
		message = n > 0 ? `The folder and the ${n} note${n !== 1 ? "s" : ""} in it will be deleted from disk.` : "The empty folder will be deleted.";
	}
	if (!(await confirmAction(isFolder ? "Delete folder?" : "Delete note?", message, { ok: "Delete", danger: true }))) return;
	try {
		markWrite();
		if (isFolder) await api.removeFolder(path);
		else await api.remove(path);
		await after();
		const open = state.page?.path;
		if (open && (open === path || open.startsWith(path + "/"))) {
			showMessage("Deleted", isFolder ? "The folder containing this note was deleted." : "This note was deleted.");
		}
	} catch (err) {
		await tell("Couldn't delete", err.message);
	}
}

// --- Context menu ---

export function contextMenu(e, type, path, folder) {
	const menu = $("#context-menu");
	const ul = $("ul", menu);
	const where = type === "folder" ? path : type === "note" ? parentFolder(path) : "";
	const items = [];
	if (!state.config.readOnly) {
		items.push({ label: "New Note", action: () => newNote(where) });
		items.push({ label: "New Folder", action: () => newFolder(where) });
		if (type !== "root") {
			items.push({ separator: true });
			items.push({ label: "Rename…", action: () => rename(path, type === "folder") });
			items.push({ label: "Delete…", danger: true, action: () => remove(path, type === "folder", folder) });
		}
	}
	if (type === "note") {
		if (items.length) items.push({ separator: true });
		items.push({ label: "Copy Link", action: () => navigator.clipboard?.writeText(linkTo(path)) });
	}
	if (items.length === 0) return;

	ul.replaceChildren(...items.map(item => item.separator
		? el("li", { className: "separator", role: "separator" })
		: el("li", {
			role: "menuitem", tabIndex: -1, className: item.danger ? "danger" : "",
			onclick: () => { hideMenu(); item.action(); },
			onkeydown: ev => { if (ev.key === "Enter") { hideMenu(); item.action(); } },
		}, item.label)));

	show(menu);
	const rect = menu.getBoundingClientRect();
	menu.style.left = Math.min(e.clientX, window.innerWidth - rect.width - 4) + "px";
	menu.style.top = Math.min(e.clientY, window.innerHeight - rect.height - 4) + "px";
}

function hideMenu() {
	show($("#context-menu"), false);
}

export function initActions() {
	document.addEventListener("click", hideMenu);
	document.addEventListener("keydown", e => { if (e.key === "Escape") hideMenu(); });
	$("#btn-new").addEventListener("click", () => newNote(state.page ? parentFolder(state.page.path) : ""));
}
