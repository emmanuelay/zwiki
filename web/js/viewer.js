// Showing notes: navigation and history, rendering a Page from the API,
// links, the outline and backlinks, and the other views (tag lists,
// broken links, messages).

import { api, encodePath, ApiError } from "./api.js";
import { state } from "./state.js";
import { $, el, show, isMobile, noteName, parentFolder, slugify } from "./dom.js";
import { prepareDiagrams, renderDiagrams } from "./diagrams.js";
import { renderTagBar } from "./tags.js";
import { confirmDiscard, resetEditor } from "./editor.js";
import { revealInTree } from "./tree.js";
import { toggleSidebar } from "./theme.js";
import { createNoteNamed } from "./actions.js";

const viewer = () => $("#viewer");

// Opens a note. Options:
//   anchor     heading id to scroll to
//   push       add a browser history entry (default true)
//   keepScroll keep the current scroll position (reloads after disk changes)
//   replace    replace the current history entry instead (first load)
//   force      don't ask about unsaved edits
export async function openNote(path, { anchor = "", push = true, replace = false, keepScroll = false, force = false } = {}) {
	if (!force && !(await confirmDiscard())) return false;

	let page;
	try {
		page = await api.note(path);
	} catch (err) {
		if (err instanceof ApiError && (err.status === 404 || err.status === 400)) {
			showMessage("Not found", `There's no note at ${path}.`);
			if (push) history.pushState({ path }, "", encodePath(path));
			return false;
		}
		showMessage("Something went wrong", err.message);
		return false;
	}

	const scrollTop = viewer().scrollTop;
	renderPage(page);
	localStorage.setItem("currentNode", page.path);
	const url = encodePath(page.path) + (anchor ? "#" + encodeURIComponent(anchor) : "");
	if (replace) history.replaceState({ path: page.path }, "", url);
	else if (push) history.pushState({ path: page.path }, "", url);
	if (anchor) {
		requestAnimationFrame(() => scrollToAnchor(anchor, { replace: false }));
	} else if (keepScroll) {
		viewer().scrollTop = scrollTop;
	}
	if (isMobile()) toggleSidebar(false);
	return true;
}

// Renders a page (from /api/notes) as the current view.
export function renderPage(page) {
	state.page = page;
	state.metaDraft = null;
	resetEditor();
	hideNotice();

	setTitle(page.title);
	const v = viewer();
	v.replaceChildren();
	if (page.parseError) {
		v.append(el("p", { className: "parse-warning" },
			"The frontmatter of this note couldn't be read, so it's shown as text: " + page.parseError));
	}
	v.append(renderTagBar(page.meta));

	const article = el("article", { className: "note" });
	article.innerHTML = page.html; // sanitised by the server
	prepareDiagrams(article);
	article.querySelectorAll("pre code").forEach(code => window.hljs?.highlightElement(code));
	v.append(article);
	renderDiagrams(article);

	show(v);
	show($("#btn-edit"), !state.config.readOnly);
	show($("#btn-save"), false);
	renderOutline(page.headings, page.backlinks);
	v.scrollTop = 0;
	$("#outline").scrollTop = 0;
	revealInTree(page.path);
}

// Other views: a title and whatever render() puts in the viewer.
export function showView(title, render) {
	state.page = null;
	resetEditor();
	hideNotice();
	setTitle(title);
	show($("#btn-edit"), false);
	show($("#btn-save"), false);
	const v = viewer();
	v.replaceChildren(el("div", { className: "note" }, render()));
	show(v);
	v.scrollTop = 0;
	renderOutline([], []);
	revealInTree("");
}

export function showMessage(title, text) {
	showView(title, () => el("p", { className: "view-message" }, text));
}

function setTitle(title) {
	$("#content-title").textContent = title;
	const app = state.config.title || "zwiki";
	document.title = title && title !== app ? `${title} — ${app}` : app;
}

// --- Links ---

function onViewerClick(e) {
	const a = e.target.closest("a");
	if (!a || !viewer().contains(a)) return;
	// Let the browser open new tabs and windows itself
	if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;

	if (a.dataset.missing !== undefined) {
		e.preventDefault();
		offerToCreate(a.dataset.missing);
		return;
	}
	if (a.dataset.path) {
		e.preventDefault();
		openNote(a.dataset.path, { anchor: a.dataset.anchor || "" });
		return;
	}
	const href = a.getAttribute("href") || "";
	if (href.startsWith("#") && href.length > 1) {
		e.preventDefault();
		scrollToAnchor(decodeURIComponent(href.slice(1)));
	}
}

async function offerToCreate(target) {
	if (state.config.readOnly) return;
	const folder = state.page ? parentFolder(state.page.path) : "";
	const name = noteName(target);
	const path = target.includes("/") ? "/" + target.replace(/^\//, "") : folder + "/" + name;
	await createNoteNamed(path, { confirmFirst: true });
}

export function scrollToAnchor(anchor, { replace = true } = {}) {
	const v = viewer();
	const target = v.querySelector(`[id="${CSS.escape(anchor)}"]`)
		|| v.querySelector(`[id="${CSS.escape(slugify(anchor))}"]`);
	if (!target) return false;
	target.scrollIntoView({ behavior: "smooth" });
	if (replace) history.replaceState(history.state, "", location.pathname + "#" + encodeURIComponent(target.id));
	return true;
}

// --- Outline and backlinks ---

function nest(headings) {
	const root = [];
	const stack = [];
	for (const h of headings) {
		const entry = { ...h, children: [] };
		while (stack.length && stack[stack.length - 1].level >= entry.level) stack.pop();
		(stack.length ? stack[stack.length - 1].children : root).push(entry);
		stack.push(entry);
	}
	return root;
}

function outlineList(entries, onPick) {
	return el("ul", {}, entries.map(entry => el("li", {},
		el("a", { href: entry.id ? "#" + entry.id : "#", onclick: e => { e.preventDefault(); onPick(entry); } }, entry.text),
		entry.children.length ? outlineList(entry.children, onPick) : null,
	)));
}

// headings: [{level, text, id}]; onPick defaults to scrolling the viewer.
export function renderOutline(headings, backlinks, onPick) {
	const outline = $("#outline");
	outline.replaceChildren();
	const pick = onPick || (entry => scrollToAnchor(entry.id));
	if (headings.length) {
		outline.append(el("div", { className: "outline-title" }, "On this page"), outlineList(nest(headings), pick));
	}
	if (backlinks && backlinks.length) {
		outline.append(
			el("div", { className: "outline-title backlinks-title" }, "Linked from"),
			el("ul", { className: "backlinks" }, backlinks.map(ref => el("li", {},
				el("a", { href: encodePath(ref.path), dataset: { path: ref.path }, onclick: e => {
					if (e.metaKey || e.ctrlKey) return;
					e.preventDefault();
					openNote(ref.path);
				} }, ref.title)))),
		);
	}
	show(outline, headings.length > 0 || (backlinks && backlinks.length > 0));
}

// --- Notice bar (changes on disk, restarts) ---

export function showNotice(text, actionLabel, action) {
	$("#disk-notice-text").textContent = text;
	const btn = $("#disk-notice-action");
	btn.textContent = actionLabel;
	btn.onclick = () => { hideNotice(); action(); };
	$("#disk-notice-dismiss").onclick = hideNotice;
	show($("#disk-notice"));
}

export function hideNotice() {
	show($("#disk-notice"), false);
}

// --- Views ---

export function showTag(tag) {
	const lower = tag.toLowerCase();
	const matches = state.notes.filter(n => (n.tags || []).some(t => t.toLowerCase() === lower));
	showView("Tag: " + tag, () => matches.length === 0
		? el("p", { className: "view-message" }, "No notes have this tag.")
		: [
			el("h1", {}, `${matches.length} note${matches.length !== 1 ? "s" : ""} tagged “${tag}”`),
			el("ul", { className: "note-list" }, matches.map(n => el("li", {},
				el("a", { href: encodePath(n.path), dataset: { path: n.path } }, n.title),
				n.tags?.length ? el("span", { className: "note-list-tags" }, n.tags.join(", ")) : null,
				el("span", { className: "note-list-path" }, n.path),
			))),
		]);
}

export async function showBrokenLinks() {
	let broken;
	try {
		broken = await api.brokenLinks();
	} catch (err) {
		showMessage("Broken links", err.message);
		return;
	}
	const byNote = new Map();
	for (const b of broken) {
		if (!byNote.has(b.from.path)) byNote.set(b.from.path, { ref: b.from, targets: [] });
		byNote.get(b.from.path).targets.push(b.target);
	}
	showView("Broken links", () => broken.length === 0
		? el("p", { className: "view-message" }, "Every link points to a note that exists.")
		: [
			el("h1", {}, `${broken.length} broken link${broken.length !== 1 ? "s" : ""} in ${byNote.size} note${byNote.size !== 1 ? "s" : ""}`),
			el("ul", { className: "note-list" }, [...byNote.values()].map(({ ref, targets }) => el("li", {},
				el("a", { href: encodePath(ref.path), dataset: { path: ref.path } }, ref.title),
				el("span", { className: "note-list-tags" }, "→ " + targets.join(", ")),
				el("span", { className: "note-list-path" }, ref.path),
			))),
		]);
}

export function initViewer() {
	viewer().addEventListener("click", onViewerClick);
	window.addEventListener("popstate", e => {
		const path = e.state?.path || pathFromLocation();
		if (path) openNote(path, { push: false, anchor: decodeURIComponent(location.hash.slice(1)) });
	});
}

// The note in the address bar ("/adr/adr.md"), if any.
export function pathFromLocation() {
	let p = location.pathname;
	try { p = decodeURIComponent(p); } catch (_) {}
	return /\.md$/i.test(p) ? p : "";
}
