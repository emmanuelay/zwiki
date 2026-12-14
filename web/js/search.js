// The ⌘K search panel, with tag facets to narrow the results.

import { api } from "./api.js";
import { $, el, show } from "./dom.js";
import { openNote } from "./viewer.js";

let timer = null;
let results = [];
let facets = [];
let filters = new Set();
let active = -1;
let lastFocus = null;

export function isSearchOpen() {
	return !$("#search-backdrop").classList.contains("hidden");
}

export function openSearch() {
	lastFocus = document.activeElement;
	reset();
	show($("#search-backdrop"));
	const input = $("#search-input");
	input.value = "";
	input.focus();
}

export function closeSearch() {
	if (!isSearchOpen()) return;
	show($("#search-backdrop"), false);
	reset();
	lastFocus?.focus?.();
}

function reset() {
	results = [];
	facets = [];
	filters = new Set();
	active = -1;
	$("#search-results").replaceChildren();
	$("#search-facets").replaceChildren();
	show($("#search-facets"), false);
}

async function run(q) {
	if (!q) {
		reset();
		return;
	}
	try {
		const data = await api.search(q);
		// A newer query may have finished first
		if ($("#search-input").value.trim() !== q) return;
		results = data.results || [];
		facets = data.facets || [];
	} catch (err) {
		$("#search-results").replaceChildren(el("div", { className: "search-empty" }, "Search failed: " + err.message));
		return;
	}
	filters = new Set([...filters].filter(f => facets.some(x => x.term === f)));
	renderFacets();
	renderResults();
}

function renderFacets() {
	const box = $("#search-facets");
	box.replaceChildren(...facets.map(f => el("button", {
		type: "button", className: "search-facet-chip" + (filters.has(f.term) ? " active" : ""),
		"aria-pressed": String(filters.has(f.term)),
		onclick: () => {
			filters.has(f.term) ? filters.delete(f.term) : filters.add(f.term);
			renderFacets();
			renderResults();
			$("#search-input").focus();
		},
	}, `${f.term} (${f.count})`)));
	show(box, facets.length > 0);
}

function renderResults() {
	active = -1;
	const shown = results.filter(r => [...filters].every(f => (r.tags || []).includes(f)));
	const box = $("#search-results");
	if (shown.length === 0) {
		box.replaceChildren(el("div", { className: "search-empty" }, "No results"));
		return;
	}
	box.replaceChildren(...shown.map(r => {
		const fragment = Object.values(r.fragments || {}).flat()[0];
		const frag = el("div", { className: "search-item-fragment" });
		// Fragments come from the search index: escaped text with <mark> only
		if (fragment) frag.innerHTML = fragment;
		return el("div", {
			className: "search-item", role: "option",
			onclick: () => { closeSearch(); openNote(r.path); },
		},
		el("div", { className: "search-item-title" }, r.title || r.path),
		el("div", { className: "search-item-path" }, r.path),
		fragment ? frag : null);
	}));
}

function highlight() {
	const items = [...$("#search-results").querySelectorAll(".search-item")];
	items.forEach((item, i) => item.classList.toggle("active", i === active));
	items[active]?.scrollIntoView({ block: "nearest" });
}

export function initSearch() {
	const input = $("#search-input");
	input.addEventListener("input", () => {
		clearTimeout(timer);
		timer = setTimeout(() => run(input.value.trim()), 150);
	});
	input.addEventListener("keydown", e => {
		const items = $("#search-results").querySelectorAll(".search-item");
		if (e.key === "ArrowDown") {
			e.preventDefault();
			active = Math.min(active + 1, items.length - 1);
			highlight();
		} else if (e.key === "ArrowUp") {
			e.preventDefault();
			active = Math.max(active - 1, 0);
			highlight();
		} else if (e.key === "Enter") {
			e.preventDefault();
			(items[active] || items[0])?.click();
		}
	});
	$("#search-backdrop").addEventListener("click", e => {
		if (e.target === e.currentTarget) closeSearch();
	});
	$("#btn-search").addEventListener("click", openSearch);
}
