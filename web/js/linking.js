// Links between notes, as the editor writes and checks them: relative
// markdown links ("../arkitektur/oversikt.md#databas"), resolved the same way
// the server does. Paths here are wiki paths with a leading slash.

import { api } from "./api.js";
import { state } from "./state.js";

const SCHEME = /^[a-z][a-z0-9+.-]*:/i;

// "/a/b/c.md" -> "/a/b"; "/c.md" -> ""
export function noteDir(path) {
	return path.slice(0, path.lastIndexOf("/"));
}

// The link from the note at fromPath to toPath: "../x/y.md".
export function relativeLink(fromPath, toPath) {
	const from = noteDir(fromPath).split("/").filter(Boolean);
	const to = toPath.split("/").filter(Boolean);
	let i = 0;
	while (i < from.length && i < to.length - 1 && from[i] === to[i]) i++;
	return "../".repeat(from.length - i) + to.slice(i).join("/");
}

// Escapes only what would break a link destination, so names stay readable
// (as the server does when it rewrites links after a move).
export function escapeLinkPath(p) {
	return p.replace(/[% ()<>]/g, c => "%" + c.charCodeAt(0).toString(16).toUpperCase().padStart(2, "0"));
}

export function isExternal(dest) {
	return SCHEME.test(dest) || dest.startsWith("//");
}

// Splits a destination into the wiki path it points at (or "" for links
// within the note) and its #fragment. Returns null for external links and
// links that leave the wiki.
export function resolveLink(dest, fromPath) {
	dest = dest.trim().replace(/^<(.*)>$/, "$1");
	if (!dest || isExternal(dest)) return null;
	let [raw, ...frag] = dest.split("#");
	raw = raw.split("?")[0];
	const fragment = frag.join("#");
	if (raw === "") return { path: "", fragment };
	let p;
	try { p = decodeURIComponent(raw); } catch { p = raw; }
	const parts = (p.startsWith("/") ? [] : noteDir(fromPath).split("/").filter(Boolean));
	for (const seg of p.split("/")) {
		if (seg === "" || seg === ".") continue;
		if (seg === "..") {
			if (parts.length === 0) return null;
			parts.pop();
		} else {
			parts.push(seg);
		}
	}
	return { path: "/" + parts.join("/"), fragment };
}

// The note at a path, falling back to a case-insensitive match.
export function findNote(path) {
	const lower = path.toLowerCase();
	return state.notes.find(n => n.path === path) || state.notes.find(n => n.path.toLowerCase() === lower) || null;
}

// A [[wiki-link]] target, resolved as the server does: path, path + ".md",
// title, then file name, ignoring case.
export function findNoteByName(name) {
	const key = name.trim().replace(/^\/+|\/+$/g, "").toLowerCase();
	if (!key) return null;
	const byPath = p => state.notes.find(n => n.path.slice(1).toLowerCase() === p);
	return byPath(key) || byPath(key + ".md") ||
		state.notes.find(n => (n.title || "").toLowerCase() === key) ||
		state.notes.find(n => n.path.split("/").pop().replace(/\.md$/i, "").toLowerCase() === key.replace(/\.md$/, "")) ||
		null;
}

// --- Finding notes to link to ---

function scoreText(q, text) {
	if (!text) return 0;
	text = text.toLowerCase();
	if (text === q) return 120;
	if (text.startsWith(q)) return 100;
	const i = text.indexOf(q);
	if (i > 0 && /[\s\-_/.(]/.test(text[i - 1])) return 75;
	if (i > 0) return 50;
	// Letters in order: "fus" in "file upload service"
	let j = 0;
	for (const c of text) if (c === q[j]) j++;
	return j === q.length ? 15 : 0;
}

// Notes matching what was typed, best first. Matches titles, file names and
// paths; "../" and "./" in the query are ignored.
export function rankNotes(query, fromPath, limit = 40) {
	const q = query.trim().toLowerCase().replace(/^(\.\.?\/)+/, "").replace(/\.md$/, "");
	const scored = [];
	for (const n of state.notes) {
		let score = 1;
		if (q) {
			const name = n.path.split("/").pop().replace(/\.md$/i, "");
			score = Math.max(scoreText(q, n.title), scoreText(q, name) - 5, scoreText(q, n.path.slice(1)) - 30);
			if (score <= 0) continue;
		}
		// Prefer notes near this one
		if (noteDir(n.path) === noteDir(fromPath)) score += 3;
		if (n.path === fromPath) score -= 50;
		scored.push({ note: n, score });
	}
	scored.sort((a, b) => b.score - a.score || (a.note.title || "").localeCompare(b.note.title || ""));
	return scored.slice(0, limit).map(s => s.note);
}

// --- Headings, for #fragment links ---

// The heading id the server gives "1. Syfte och omfattning":
// "1-syfte-och-omfattning". Kept in step with render.slugify.
export function headingId(text) {
	return text.trim().toLowerCase().replace(/[^\p{L}\p{N}\s_-]/gu, "").replace(/\s/gu, "-");
}

// Headings in markdown text, with ids numbered like the server's
// ("x", "x-1", "x-2") and their offsets in the text.
export function headingsInText(text) {
	const headings = [];
	const seen = new Map();
	let fence = null;
	let offset = 0;
	for (const line of text.split("\n")) {
		const f = line.match(/^\s{0,3}(`{3,}|~{3,})/);
		if (f) {
			if (!fence) fence = f[1];
			else if (f[1][0] === fence[0] && f[1].length >= fence.length) fence = null;
		} else if (!fence) {
			const m = line.match(/^ {0,3}(#{1,6})\s+(.+?)(?:\s+#+)?\s*$/);
			if (m) {
				const plain = m[2]
					.replace(/!?\[([^\]]*)\]\([^)]*\)/g, "$1")
					.replace(/\[\[([^\]|]*\|)?([^\]]*)\]\]/g, "$2")
					.replace(/<[^>]+>/g, "")
					.replace(/[*`]|~~/g, "");
				let id = headingId(plain);
				const n = seen.get(id) || 0;
				seen.set(id, n + 1);
				if (n > 0) id = `${id}-${n}`;
				headings.push({ level: m[1].length, text: plain.trim(), id, offset });
			}
		}
		offset += line.length + 1;
	}
	return headings;
}

const headingCache = new Map();

// Headings of another note, from the server, cached until notes change.
export function headingsOf(path) {
	if (!headingCache.has(path)) {
		headingCache.set(path, api.note(path).then(p => p.headings || [], () => {
			headingCache.delete(path);
			return [];
		}));
	}
	return headingCache.get(path);
}

export function clearLinkCache() {
	headingCache.clear();
}
