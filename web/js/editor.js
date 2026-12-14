// Editing: the markdown textarea, the frontmatter fields, saving (with
// conflict detection) and the Edit / View / Cancel button.

import { api, ApiError } from "./api.js";
import { state, markWrite } from "./state.js";
import { $, el, show, shake } from "./dom.js";
import { renderPage, renderOutline, openNote } from "./viewer.js";
import { choose, confirmAction, tell } from "./dialog.js";
import { loadTags } from "./tags.js";
import { refreshTree } from "./tree.js";

const editor = () => $("#editor");

export function hasUnsavedChanges() {
	if (state.editing) {
		return editor().value !== state.page.content || frontmatterChanged();
	}
	return state.metaDraft !== null;
}

// Before leaving a note with unsaved edits. Resolves true to go ahead.
export async function confirmDiscard() {
	if (!hasUnsavedChanges()) return true;
	return confirmAction("Discard your changes?", "This note has edits that haven't been saved.", { ok: "Discard", danger: true });
}

// Back to view mode without touching the page (renderPage calls this).
export function resetEditor() {
	state.editing = false;
	show($("#editor-wrapper"), false);
	closeFrontmatter();
	$("#frontmatter-fields").replaceChildren();
	setEditButton("edit");
}

export function startEditing() {
	if (!state.page || state.config.readOnly || state.editing) return;
	state.editing = true;
	const meta = state.metaDraft || state.page.meta;
	editor().value = state.page.content;
	$("#frontmatter-fields").replaceChildren(...Object.entries(meta).map(([k, v]) => fieldRow(k, v)));
	show($("#viewer"), false);
	show($("#editor-wrapper"));
	const save = $("#btn-save");
	show(save);
	save.disabled = state.metaDraft === null;
	setEditButton("view");
	editorOutline();
	editor().focus();
	editor().setSelectionRange(0, 0);
	editor().scrollTop = 0;
}

export function stopEditing() {
	if (!state.editing) return;
	renderPage(state.page);
}

// ⌘E and the Edit button. With unsaved edits the shortcut refuses (Cancel
// is a deliberate click), so a stray keystroke never throws work away.
export function toggleEditing({ fromKeyboard = false } = {}) {
	if (!state.page || state.config.readOnly) return;
	if (!state.editing) {
		startEditing();
		return;
	}
	if (hasUnsavedChanges()) {
		if (fromKeyboard) {
			shake($("#btn-edit"));
			return;
		}
		state.metaDraft = null;
	}
	stopEditing();
}

function setEditButton(mode) {
	const btn = $("#btn-edit");
	$(".btn-label", btn).textContent = { edit: "Edit", view: "View", cancel: "Cancel" }[mode];
	// ⌘E doesn't discard edits, so don't advertise it on Cancel
	show($("kbd", btn), mode !== "cancel");
	btn.classList.toggle("btn-destructive", mode === "cancel");
	btn.classList.toggle("btn-secondary", mode !== "cancel");
}

function onChange() {
	const changed = hasUnsavedChanges();
	$("#btn-save").disabled = !changed;
	setEditButton(changed ? "cancel" : "view");
}

// --- Saving ---

export async function save() {
	if (!state.page || state.config.readOnly) return;
	const btn = $("#btn-save");
	if (btn.classList.contains("hidden") || btn.disabled) return;

	const content = state.editing ? editor().value : state.page.content;
	const meta = state.editing ? collectFrontmatter() : (state.metaDraft || state.page.meta);
	await write(content, meta, state.page.version);
}

async function write(content, meta, version) {
	const btn = $("#btn-save");
	btn.disabled = true;
	try {
		markWrite();
		const page = await api.save(state.page.path, { content, meta, version });
		renderPage(page);
		loadTags();
		refreshTree();
	} catch (err) {
		btn.disabled = false;
		if (err instanceof ApiError && err.code === "conflict") {
			await resolveConflict(content, meta);
		} else {
			await tell("Couldn't save", err.message);
		}
	}
}

// The file changed on disk after this editor loaded it.
async function resolveConflict(content, meta) {
	const choice = await choose("This note was changed elsewhere",
		"Someone or something edited the file after you started. Overwriting replaces those changes with yours.",
		[
			{ label: "Keep editing", value: "cancel" },
			{ label: "Discard mine and reload", value: "reload", className: "btn-secondary" },
			{ label: "Overwrite", value: "overwrite", default: true, className: "btn-destructive" },
		]);
	if (choice === "overwrite") {
		await write(content, meta, "");
	} else if (choice === "reload") {
		await openNote(state.page.path, { push: false, force: true });
	}
}

// --- Frontmatter fields ---

function fieldRow(key, value) {
	const row = el("div", { className: "fm-row" },
		el("input", { type: "text", className: "fm-input fm-key", value: key, placeholder: "key", "aria-label": "Field name", oninput: onChange }),
		el("input", { type: "text", className: "fm-input fm-value", value, placeholder: "value", "aria-label": "Value", oninput: onChange }),
	);
	row.append(el("button", {
		type: "button", className: "fm-remove icon-btn", title: "Remove field", "aria-label": "Remove field",
		onclick: () => { row.remove(); onChange(); },
	}, trashIcon()));
	return row;
}

function trashIcon() {
	const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
	svg.setAttribute("viewBox", "0 0 24 24");
	svg.setAttribute("class", "icon-sm");
	svg.setAttribute("fill", "none");
	svg.setAttribute("stroke", "currentColor");
	svg.setAttribute("stroke-width", "2");
	const path = document.createElementNS("http://www.w3.org/2000/svg", "path");
	path.setAttribute("stroke-linecap", "round");
	path.setAttribute("stroke-linejoin", "round");
	path.setAttribute("d", "M19 7l-.867 12.142A2 2 0 0116.138 21H7.862a2 2 0 01-1.995-1.858L5 7m5 4v6m4-6v6m1-10V4a1 1 0 00-1-1h-4a1 1 0 00-1 1v3M4 7h16");
	svg.append(path);
	return svg;
}

function collectFrontmatter() {
	const meta = {};
	for (const row of $("#frontmatter-fields").children) {
		const [k, v] = row.querySelectorAll("input");
		if (k.value.trim()) meta[k.value.trim()] = v.value.trim();
	}
	return meta;
}

function frontmatterChanged() {
	const now = collectFrontmatter();
	const before = state.page.meta || {};
	const a = Object.keys(now), b = Object.keys(before);
	return a.length !== b.length || a.some(k => now[k] !== before[k]);
}

function toggleFrontmatter() {
	const panel = $("#frontmatter-panel");
	const open = panel.classList.contains("hidden");
	show(panel, open);
	show($("#icon-fm-open"), !open);
	show($("#icon-fm-close"), open);
	if (open) $("#frontmatter-fields input")?.focus();
}

function closeFrontmatter() {
	show($("#frontmatter-panel"), false);
	show($("#icon-fm-open"));
	show($("#icon-fm-close"), false);
}

// --- Outline while editing: headings of the text; clicking one moves the
// cursor there.

let outlineTimer = null;

function editorOutline() {
	const text = editor().value;
	const headings = [];
	let fence = null;
	let offset = 0;
	for (const line of text.split("\n")) {
		const f = line.match(/^\s{0,3}(`{3,}|~{3,})/);
		if (f) {
			if (!fence) fence = f[1];
			else if (f[1][0] === fence[0] && f[1].length >= fence.length) fence = null;
		} else if (!fence) {
			const m = line.match(/^ {0,3}(#{1,6})\s+(.+?)(?:\s+#+)?\s*$/);
			if (m) headings.push({ level: m[1].length, text: m[2].replace(/[*_`]/g, ""), id: "", offset });
		}
		offset += line.length + 1;
	}
	renderOutline(headings, [], entry => {
		const ed = editor();
		ed.focus();
		ed.setSelectionRange(entry.offset, entry.offset);
		// Scroll the line into view: measure with a throwaway selection
		const before = ed.value.slice(0, entry.offset).split("\n").length - 1;
		const lineHeight = parseFloat(getComputedStyle(ed).lineHeight) || 20;
		ed.scrollTop = Math.max(0, before * lineHeight - 40);
	});
}

export function initEditor() {
	editor().addEventListener("input", () => {
		onChange();
		clearTimeout(outlineTimer);
		outlineTimer = setTimeout(editorOutline, 250);
	});
	$("#btn-edit").addEventListener("click", () => toggleEditing());
	$("#btn-save").addEventListener("click", save);
	$("#btn-frontmatter").addEventListener("click", toggleFrontmatter);
	$("#btn-add-field").addEventListener("click", () => {
		const row = fieldRow("", "");
		$("#frontmatter-fields").append(row);
		row.querySelector("input").focus();
	});
	window.addEventListener("beforeunload", e => {
		if (hasUnsavedChanges()) e.preventDefault();
	});
}
