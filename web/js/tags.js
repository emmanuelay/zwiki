// The tag bar above a note: chips that open the tag's list, and (unless the
// wiki is read-only) removing and adding tags with suggestions.

import { api } from "./api.js";
import { state } from "./state.js";
import { $, el, show } from "./dom.js";
import { showTag } from "./viewer.js";

export async function loadTags() {
	try {
		state.tags = await api.tags();
	} catch (_) {
		state.tags = [];
	}
}

export function splitTags(value) {
	return (value || "").split(",").map(t => t.trim()).filter(Boolean);
}

function currentMeta() {
	return state.metaDraft || state.page?.meta || {};
}

export function renderTagBar(meta) {
	const tags = splitTags(meta?.tags);
	const bar = el("div", { id: "content-tags", className: "tag-bar" },
		tags.map(chip),
		state.config.readOnly ? null : tagInput(tags),
	);
	show(bar, tags.length > 0 || !state.config.readOnly);
	return bar;
}

function chip(tag) {
	return el("span", { className: "tag-chip" },
		el("button", { type: "button", className: "tag-chip-text", title: `Notes tagged “${tag}”`, onclick: () => showTag(tag) }, tag),
		state.config.readOnly ? null : el("button", {
			type: "button", className: "tag-chip-remove", title: `Remove “${tag}”`, "aria-label": `Remove tag ${tag}`,
			onclick: e => { e.stopPropagation(); setTags(splitTags(currentMeta().tags).filter(t => t !== tag)); },
		}, "×"),
	);
}

function tagInput(current) {
	const input = el("input", { type: "text", id: "tag-input", className: "tag-input", placeholder: "Add tag…", autocomplete: "off", "aria-label": "Add tag" });
	const dropdown = el("div", { id: "tag-dropdown", className: "tag-dropdown hidden", role: "listbox" });
	let active = -1;

	const close = () => { show(dropdown, false); active = -1; };
	const add = value => {
		value = value.trim();
		if (value && !current.includes(value)) setTags([...current, value]);
		input.value = "";
		close();
	};
	const highlight = () => {
		const items = [...dropdown.children];
		items.forEach((item, i) => item.classList.toggle("active", i === active));
		items[active]?.scrollIntoView({ block: "nearest" });
	};

	input.addEventListener("input", () => {
		active = -1;
		const q = input.value.trim().toLowerCase();
		const matches = q ? state.tags.map(t => t.tag).filter(t => t.toLowerCase().includes(q) && !current.includes(t)) : [];
		dropdown.replaceChildren(...matches.map(m => el("div", {
			className: "tag-dropdown-item", role: "option",
			onmousedown: e => { e.preventDefault(); add(m); },
		}, m)));
		show(dropdown, matches.length > 0);
	});
	input.addEventListener("keydown", e => {
		const items = dropdown.children;
		if (e.key === "ArrowDown") {
			e.preventDefault();
			active = Math.min(active + 1, items.length - 1);
			highlight();
		} else if (e.key === "ArrowUp") {
			e.preventDefault();
			active = Math.max(active - 1, -1);
			highlight();
		} else if (e.key === "Enter") {
			e.preventDefault();
			add(active >= 0 && items[active] ? items[active].textContent : input.value);
		} else if (e.key === "Escape") {
			input.value = "";
			close();
		}
	});
	input.addEventListener("blur", close);
	return el("div", { className: "tag-input-wrapper" }, input, dropdown);
}

// Changing tags in view mode makes a draft of the meta; Save writes it.
function setTags(tags) {
	const meta = { ...currentMeta() };
	if (tags.length) meta.tags = tags.join(", ");
	else delete meta.tags;
	state.metaDraft = meta;

	const bar = $("#content-tags");
	const fresh = renderTagBar(meta);
	bar.replaceWith(fresh);
	fresh.querySelector("#tag-input")?.focus();

	const save = $("#btn-save");
	show(save);
	save.disabled = false;
}
