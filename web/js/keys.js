// Keyboard shortcuts, in one table. "mod" is ⌘ on macOS and Ctrl elsewhere.

import { save, toggleEditing } from "./editor.js";
import { openSearch, closeSearch, isSearchOpen } from "./search.js";
import { toggleOutline } from "./theme.js";
import { newNote } from "./actions.js";
import { state } from "./state.js";
import { parentFolder } from "./dom.js";

const shortcuts = [
	{ key: "s", mod: true, run: () => save(), anywhere: true },
	{ key: "e", mod: true, run: () => toggleEditing({ fromKeyboard: true }) },
	{ key: "k", mod: true, run: () => (isSearchOpen() ? closeSearch() : openSearch()), anywhere: true },
	{ key: "\\", mod: true, run: () => toggleOutline() },
	{ key: "n", mod: true, alt: true, run: () => !state.config.readOnly && newNote(state.page ? parentFolder(state.page.path) : "") },
	{ key: "Escape", run: () => closeSearch(), anywhere: true },
];

function matches(s, e) {
	const mod = e.metaKey || e.ctrlKey;
	return e.key.toLowerCase() === s.key.toLowerCase() &&
		!!s.mod === mod && !!s.alt === e.altKey && !e.shiftKey;
}

export function initKeys() {
	document.addEventListener("keydown", e => {
		// Leave keys alone while a dialog is open
		if (document.querySelector("dialog[open]")) return;
		for (const s of shortcuts) {
			if (!matches(s, e)) continue;
			if (!s.anywhere && isSearchOpen()) return;
			if (s.key !== "Escape") e.preventDefault();
			s.run();
			return;
		}
	});
}
