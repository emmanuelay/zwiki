// The markdown editor: CodeMirror 6 with link assistance.
//
//   [[       pick a note; inserts a relative link: [Title](../x/note.md)
//   ](       pick a note for the link being written; fills in empty link text
//   ](x.md#  pick a heading of that note; ](# for this note's headings
//
// Links to missing notes and headings are underlined (with a "Create note"
// fix), hovering a link shows where it goes, and ⌘-click follows it.

import {
	EditorState, EditorView, Prec, keymap, drawSelection, dropCursor, highlightActiveLine,
	highlightSpecialChars, placeholder, hoverTooltip, defaultKeymap, history, historyKeymap,
	indentWithTab, LanguageSupport, markdownLanguage, markdownKeymap, pasteURLAsLink,
	syntaxHighlighting, HighlightStyle, indentOnInput, syntaxTree, tags as t,
	autocompletion, closeBrackets, closeBracketsKeymap,
	search, searchKeymap, highlightSelectionMatches, linter, forceLinting,
} from "../vendor/codemirror/codemirror.js";

import { api, ApiError } from "./api.js";
import { state, markWrite } from "./state.js";
import { el, parentFolder } from "./dom.js";
import { tell } from "./dialog.js";
import {
	relativeLink, escapeLinkPath, resolveLink, findNote, findNoteByName,
	rankNotes, headingsInText, headingsOf, isExternal,
} from "./linking.js";

// --- Look ---

const theme = EditorView.theme({
	"&": { height: "100%", backgroundColor: "var(--bg)", color: "var(--label)", fontSize: "0.8125rem" },
	"&.cm-focused": { outline: "none" },
	".cm-scroller": { fontFamily: "var(--font-mono)", lineHeight: "1.7", overflow: "auto" },
	".cm-content": {
		caretColor: "var(--accent)",
		padding: "clamp(1rem, 4vw, 3rem) 3.5rem clamp(1rem, 4vw, 3rem) clamp(1rem, 4vw, 3rem)",
	},
	".cm-line": { padding: "0" },
	".cm-cursor, .cm-dropCursor": { borderLeftColor: "var(--accent)", borderLeftWidth: "2px" },
	".cm-selectionBackground": { backgroundColor: "var(--accent-tint) !important" },
	"&.cm-focused .cm-selectionBackground": { backgroundColor: "var(--accent-tint-strong) !important" },
	".cm-activeLine": { backgroundColor: "var(--fill-subtle)" },
	".cm-selectionMatch": { backgroundColor: "var(--fill)" },
	".cm-searchMatch": { backgroundColor: "color-mix(in srgb, var(--yellow) 35%, transparent)" },
	".cm-searchMatch-selected": { backgroundColor: "color-mix(in srgb, var(--yellow) 70%, transparent)" },

	".cm-tooltip": {
		backgroundColor: "var(--bg-elevated)", color: "var(--label)", border: "1px solid var(--separator)",
		borderRadius: "var(--radius)", boxShadow: "var(--shadow-popover)", overflow: "hidden",
	},
	".cm-tooltip.cm-tooltip-autocomplete > ul": { fontFamily: "var(--font)", maxHeight: "16rem", minWidth: "18rem", maxWidth: "32rem" },
	".cm-tooltip.cm-tooltip-autocomplete > ul > li": { padding: "0.3rem 0.75rem", lineHeight: "1.35", display: "flex", flexDirection: "column" },
	".cm-tooltip-autocomplete ul li[aria-selected]": { backgroundColor: "var(--accent)", color: "#fff" },
	".cm-tooltip-autocomplete ul li[aria-selected] .cm-completionDetail": { color: "rgba(255,255,255,0.8)" },
	".cm-completionLabel": { fontSize: "0.8125rem" },
	".cm-completionMatchedText": { textDecoration: "none", fontWeight: "600" },
	".cm-completionDetail": { fontStyle: "normal", fontFamily: "var(--font-mono)", fontSize: "0.6875rem", color: "var(--label-3)", marginLeft: "0" },
	".cm-completionInfo": { padding: "0.5rem 0.75rem", fontFamily: "var(--font)" },

	".cm-lintRange-warning, .cm-lintRange-error": {
		backgroundImage: "none",
		textDecoration: "underline wavy var(--orange)",
		textDecorationSkipInk: "none",
		textUnderlineOffset: "3px",
	},
	".cm-tooltip-lint": { fontFamily: "var(--font)", fontSize: "0.75rem" },
	".cm-diagnostic": { padding: "0.4rem 0.75rem", borderLeft: "3px solid var(--orange)" },
	".cm-diagnosticAction": {
		backgroundColor: "var(--accent)", color: "#fff", borderRadius: "var(--radius-sm)",
		padding: "0.1rem 0.5rem", marginLeft: "0.5rem", font: "inherit",
	},
	".cm-link-hover": { fontFamily: "var(--font)", fontSize: "0.75rem", padding: "0.4rem 0.75rem", maxWidth: "26rem" },
	".cm-link-hover .hint": { color: "var(--label-3)", marginTop: "0.15rem" },

	".cm-panels": { backgroundColor: "var(--bg-sidebar)", color: "var(--label)", fontFamily: "var(--font)" },
	".cm-panels.cm-panels-top": { borderBottom: "1px solid var(--separator)" },
	".cm-search": { fontSize: "0.75rem", padding: "0.4rem 0.75rem" },
	".cm-search input, .cm-search button": { font: "inherit" },
	".cm-textfield": {
		border: "1px solid var(--separator)", borderRadius: "var(--radius-sm)",
		backgroundColor: "var(--bg)", color: "var(--label)", padding: "0.15rem 0.4rem",
	},
	".cm-button": {
		backgroundImage: "none", backgroundColor: "var(--fill)", color: "var(--label)",
		border: "0", borderRadius: "var(--radius-sm)", padding: "0.15rem 0.5rem",
	},
	".cm-panel.cm-search [name=close]": { color: "var(--label-3)" },
});

const highlight = HighlightStyle.define([
	{ tag: t.heading1, fontWeight: "700", fontSize: "1.2em" },
	{ tag: t.heading2, fontWeight: "700", fontSize: "1.1em" },
	{ tag: [t.heading3, t.heading4, t.heading5, t.heading6], fontWeight: "700" },
	{ tag: t.strong, fontWeight: "700" },
	{ tag: t.emphasis, fontStyle: "italic" },
	{ tag: t.strikethrough, textDecoration: "line-through" },
	{ tag: t.link, color: "var(--accent)" },
	{ tag: t.url, color: "var(--label-3)" },
	{ tag: [t.processingInstruction, t.contentSeparator, t.labelName], color: "var(--label-3)" },
	{ tag: t.monospace, color: "var(--purple)" },
	{ tag: t.quote, color: "var(--label-2)" },
	{ tag: [t.comment, t.meta], color: "var(--label-3)" },
]);

// --- Link completion ---

// Text on the cursor's line up to the cursor
function lineBefore(ctx) {
	const line = ctx.state.doc.lineAt(ctx.pos);
	return line.text.slice(0, ctx.pos - line.from);
}

function noteOption(note, fromPath) {
	const rel = relativeLink(fromPath, note.path);
	return { note, rel, label: note.title || note.label || rel, detail: rel, type: "text" };
}

async function linkCompletions(ctx) {
	if (!state.page) return null;
	const from = state.page.path;
	const before = lineBefore(ctx);

	// Inside the inline code or a code block: no suggestions
	const node = syntaxTree(ctx.state).resolveInner(ctx.pos, -1);
	for (let n = node; n; n = n.parent) {
		if (["InlineCode", "FencedCode", "CodeBlock", "CodeText"].includes(n.name)) return null;
	}

	// [[query  -> a new link
	let m = before.match(/\[\[([^[\]]*)$/);
	if (m) {
		const query = m[1];
		const start = ctx.pos - m[0].length;
		// closeBrackets may have added "]]" after the cursor
		const after = ctx.state.sliceDoc(ctx.pos, ctx.pos + 2);
		const end = ctx.pos + (after.match(/^\]{0,2}/)[0].length);
		const options = rankNotes(query, from).map(note => {
			const o = noteOption(note, from);
			return {
				...o,
				apply: (view) => insertLink(view, start, end, o.label, o.rel),
			};
		});
		if (query.trim() && !state.config.readOnly && !findNoteByName(query)) {
			options.push({
				label: `Create “${query.trim()}”`,
				detail: "new note in this folder",
				type: "keyword",
				apply: (view) => createAndLink(view, start, end, query.trim()),
			});
		}
		return { from: start + 2, to: ctx.pos, options, filter: false };
	}

	// ](dest  -> the destination of a link being written (not images)
	m = before.match(/(!?)\[([^\]]*)\]\(([^()\s]*)$/);
	if (m && !m[1]) {
		const dest = m[3];
		const hash = dest.indexOf("#");
		if (hash >= 0) return headingCompletions(dest.slice(0, hash), ctx.pos - dest.length + hash + 1, ctx);
		const destFrom = ctx.pos - dest.length;
		const textFrom = ctx.pos - m[0].length + 1;
		const textEmpty = m[2] === "";
		const options = rankNotes(dest, from).map(note => {
			const o = noteOption(note, from);
			return {
				...o,
				apply: (view) => {
					const changes = [{ from: destFrom, to: ctx.pos, insert: escapeLinkPath(o.rel) }];
					let cursor = destFrom + escapeLinkPath(o.rel).length;
					if (textEmpty) {
						changes.push({ from: textFrom, insert: o.label });
						cursor += o.label.length;
					}
					// Step past a ")" that closeBrackets added
					if (view.state.sliceDoc(ctx.pos, ctx.pos + 1) === ")") cursor += 1;
					view.dispatch({ changes, selection: { anchor: cursor }, userEvent: "input.complete" });
				},
			};
		});
		return { from: destFrom, to: ctx.pos, options, filter: false };
	}
	return null;
}

// Headings of the note a link points at ("" for this note).
async function headingCompletions(notePart, from, ctx) {
	let headings;
	if (notePart === "") {
		headings = headingsInText(ctx.state.doc.toString());
	} else {
		const target = resolveLink(notePart, state.page.path);
		const note = target && findNote(target.path);
		if (!note) return null;
		headings = await headingsOf(note.path);
		if (ctx.aborted) return null;
	}
	return {
		from,
		options: headings.map(h => ({
			label: h.text,
			detail: "#" + h.id,
			apply: h.id,
			boost: -h.level,
			type: "property",
		})),
	};
}

function insertLink(view, from, to, text, rel) {
	const insert = `[${text}](${escapeLinkPath(rel)})`;
	view.dispatch({
		changes: { from, to, insert },
		selection: { anchor: from + insert.length },
		userEvent: "input.complete",
	});
}

// Creates the note next to this one, then links to it.
async function createAndLink(view, from, to, name) {
	const path = parentFolder(state.page.path) + "/" + name.replace(/\.md$/i, "") + ".md";
	insertLink(view, from, to, name, relativeLink(state.page.path, path));
	await createNote(view, path);
}

// Creates a note, then checks the links again once the tree knows it.
async function createNote(view, path) {
	try {
		markWrite();
		await api.create(path);
		await onNotesCreated();
		forceLinting(view);
	} catch (err) {
		if (!(err instanceof ApiError && err.code === "exists")) {
			await tell("Couldn't create the note", err.message);
		}
	}
}

let onNotesCreated = () => {};

// --- Finding the link under a position ---

// The link at pos: { dest, from, to } for a markdown link, or { name, ... }
// for a [[wiki-link]].
function linkAt(state, pos) {
	for (let n = syntaxTree(state).resolveInner(pos, 1); n; n = n.parent) {
		if (n.name === "Link" || n.name === "Image") {
			const url = n.getChild("URL");
			if (url) return { dest: state.sliceDoc(url.from, url.to), from: n.from, to: n.to };
			return null;
		}
		if (n.name === "Autolink") {
			const url = n.getChild("URL");
			if (url) return { dest: state.sliceDoc(url.from, url.to), from: n.from, to: n.to };
		}
	}
	const line = state.doc.lineAt(pos);
	for (const m of line.text.matchAll(/\[\[([^[\]|#]*)(?:#([^[\]|]*))?(?:\|[^[\]]*)?\]\]/g)) {
		const from = line.from + m.index, to = from + m[0].length;
		if (pos >= from && pos <= to) return { name: m[1], fragment: m[2] || "", from, to };
	}
	return null;
}

// Where a link goes: { note, fragment }, { url } or { missing }.
function targetOf(link) {
	if (link.name !== undefined) {
		if (!link.name) return { note: state.page, fragment: link.fragment };
		const note = findNoteByName(link.name);
		return note ? { note, fragment: link.fragment } : { missing: link.name };
	}
	if (isExternal(link.dest)) return { url: link.dest };
	const r = resolveLink(link.dest, state.page.path);
	if (!r) return { missing: link.dest };
	if (r.path === "") return { note: state.page, fragment: r.fragment };
	const note = findNote(r.path);
	if (note) return { note, fragment: r.fragment };
	if (!/\.md$/i.test(r.path)) return { file: r.path };
	return { missing: r.path };
}

let followLink = () => {};

const clickToFollow = EditorView.domEventHandlers({
	mousedown(event, view) {
		if (!(event.metaKey || event.ctrlKey) || event.button !== 0) return false;
		const pos = view.posAtCoords({ x: event.clientX, y: event.clientY });
		const link = pos !== null && linkAt(view.state, pos);
		if (!link) return false;
		event.preventDefault();
		const target = targetOf(link);
		if (target.url) window.open(target.url, "_blank", "noopener");
		else if (target.note) followLink(target.note.path, target.fragment);
		else if (target.file) window.open(target.file, "_blank", "noopener");
		return true;
	},
});

const linkHover = hoverTooltip((view, pos) => {
	if (!state.page) return null;
	const link = linkAt(view.state, pos);
	if (!link) return null;
	const target = targetOf(link);
	let text;
	if (target.note) {
		text = target.note === state.page ? "This note" : (target.note.title || target.note.path);
		if (target.fragment) text += " › " + target.fragment;
	} else if (target.url) {
		text = target.url;
	} else if (target.file) {
		text = target.file.slice(1);
	} else {
		return null; // the lint underline explains missing notes
	}
	const mod = navigator.platform.startsWith("Mac") ? "⌘" : "Ctrl";
	return {
		pos: link.from, end: link.to, above: true,
		create: () => ({ dom: el("div", { className: "cm-link-hover" }, el("div", {}, text), el("div", { className: "hint" }, `${mod}-click to open`)) }),
	};
}, { hoverTime: 400 });

// --- Checking links ---

const linkCheck = linter(async view => {
	if (!state.page) return [];
	const doc = view.state;
	const found = [];
	syntaxTree(doc).iterate({
		enter(n) {
			if (n.name === "FencedCode" || n.name === "CodeBlock" || n.name === "InlineCode") return false;
			if (n.name === "URL" && ["Link", "LinkReference"].includes(n.node.parent?.name)) {
				found.push({ dest: doc.sliceDoc(n.from, n.to), from: n.from, to: n.to });
			}
		},
	});
	const text = doc.doc.toString();
	for (const m of text.matchAll(/\[\[([^[\]|#]*)(?:#([^[\]|]*))?(?:\|[^[\]]*)?\]\]/g)) {
		const inCode = syntaxTree(doc).resolveInner(m.index + 2, 1);
		let code = false;
		for (let n = inCode; n; n = n.parent) if (/Code/.test(n.name)) code = true;
		if (!code) found.push({ name: m[1], fragment: m[2] || "", from: m.index, to: m.index + m[0].length });
	}

	const own = headingsInText(text);
	const diagnostics = [];
	for (const link of found) {
		const target = targetOf(link);
		if (target.missing) {
			diagnostics.push({
				from: link.from, to: link.to, severity: "warning",
				message: `No note at ${target.missing.replace(/^\//, "")}`,
				actions: link.name === undefined && /\.md$/i.test(target.missing) && !state.config.readOnly ? [{
					name: "Create note",
					apply: v => createNote(v, target.missing),
				}] : [],
			});
		} else if (target.note && target.fragment) {
			const headings = target.note === state.page ? own : await headingsOf(target.note.path);
			const ids = new Set(headings.map(h => h.id));
			if (!ids.has(target.fragment) && !ids.has(target.fragment.toLowerCase())) {
				diagnostics.push({
					from: link.from, to: link.to, severity: "warning",
					message: `No heading #${target.fragment} in ${target.note === state.page ? "this note" : target.note.title}`,
				});
			}
		}
	}
	return diagnostics;
}, { delay: 500 });

// --- The editor ---

// createEditor puts an editor in parent. onChange runs after every edit;
// onFollow(path, fragment) when a link is ⌘-clicked; onCreated after it
// creates a note.
export function createEditor(parent, { onChange, onFollow, onCreated }) {
	followLink = onFollow;
	onNotesCreated = onCreated;

	const extensions = [
		history(),
		drawSelection(),
		dropCursor(),
		highlightSpecialChars(),
		highlightActiveLine(),
		highlightSelectionMatches(),
		indentOnInput(),
		EditorState.allowMultipleSelections.of(true),
		EditorView.lineWrapping,
		EditorView.contentAttributes.of({ spellcheck: "true", "aria-label": "Note text" }),
		new LanguageSupport(markdownLanguage),
		// Only brackets: quotes and apostrophes are prose
		markdownLanguage.data.of({ closeBrackets: { brackets: ["(", "["] } }),
		closeBrackets(),
		syntaxHighlighting(highlight),
		theme,
		search({ top: true }),
		pasteURLAsLink,
		autocompletion({
			override: [linkCompletions],
			icons: false,
			activateOnTyping: true,
			closeOnBlur: true,
		}),
		linkCheck,
		linkHover,
		clickToFollow,
		placeholder("Start writing… Type [[ to link to another note."),
		Prec.high(keymap.of(markdownKeymap)),
		keymap.of([
			...closeBracketsKeymap,
			...defaultKeymap,
			...searchKeymap,
			...historyKeymap,
			indentWithTab,
		]),
		EditorView.updateListener.of(u => {
			if (u.docChanged) onChange();
		}),
	];

	const view = new EditorView({ parent, state: EditorState.create({ doc: "", extensions }) });

	return {
		view,
		getText: () => view.state.doc.toString(),
		// New text: fresh undo history, cursor at the top
		setText(text) {
			view.setState(EditorState.create({ doc: text, extensions }));
			view.scrollDOM.scrollTop = 0;
		},
		focus: () => view.focus(),
		goTo(offset) {
			view.dispatch({
				selection: { anchor: offset },
				effects: EditorView.scrollIntoView(offset, { y: "start", yMargin: 40 }),
			});
			view.focus();
		},
	};
}
