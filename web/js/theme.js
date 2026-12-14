// Appearance preferences: dark mode, outline panel, sidebar.

import { $, show } from "./dom.js";

const darkQuery = window.matchMedia("(prefers-color-scheme: dark)");
const listeners = [];

export function isDark() {
	return document.documentElement.classList.contains("dark");
}

// Called with the new value whenever the colour scheme changes.
export function onThemeChange(fn) {
	listeners.push(fn);
}

function applyDark(dark) {
	document.documentElement.classList.toggle("dark", dark);
	show($("#icon-sun"), dark);
	show($("#icon-moon"), !dark);
	$("#hljs-light").media = dark ? "none" : "all";
	$("#hljs-dark").media = dark ? "all" : "none";
	listeners.forEach(fn => fn(dark));
}

export function toggleDark() {
	const dark = !isDark();
	localStorage.setItem("darkMode", String(dark));
	applyDark(dark);
}

// The outline panel's visibility is a preference, separate from the
// "hidden" class views use to show or hide it per page.
function applyOutline() {
	const visible = localStorage.getItem("outlineVisible") !== "false";
	document.documentElement.classList.toggle("outline-collapsed", !visible);
	const btn = $("#btn-outline");
	btn.setAttribute("aria-pressed", String(visible));
	btn.title = visible ? "Hide outline" : "Show outline";
}

export function toggleOutline() {
	const visible = localStorage.getItem("outlineVisible") !== "false";
	localStorage.setItem("outlineVisible", String(!visible));
	applyOutline();
}

export function toggleSidebar(open) {
	const toc = $("#toc");
	const isOpen = open ?? !toc.classList.contains("sidebar-open");
	toc.classList.toggle("sidebar-open", isOpen);
	show($("#sidebar-backdrop"), isOpen);
}

function initResize() {
	const handle = $("#resize-handle");
	const toc = $("#toc");
	const saved = parseInt(localStorage.getItem("sidebarWidth"), 10);
	if (saved) toc.style.width = saved + "px";
	let dragging = false;

	handle.addEventListener("pointerdown", e => {
		e.preventDefault();
		dragging = true;
		handle.setPointerCapture(e.pointerId);
		document.body.classList.add("resizing");
	});
	handle.addEventListener("pointermove", e => {
		if (dragging) toc.style.width = Math.max(150, Math.min(e.clientX, 600)) + "px";
	});
	handle.addEventListener("pointerup", () => {
		if (!dragging) return;
		dragging = false;
		document.body.classList.remove("resizing");
		localStorage.setItem("sidebarWidth", parseInt(toc.style.width, 10));
	});
}

export function initTheme() {
	const stored = localStorage.getItem("darkMode");
	applyDark(stored !== null ? stored === "true" : darkQuery.matches);
	darkQuery.addEventListener("change", e => {
		if (localStorage.getItem("darkMode") === null) applyDark(e.matches);
	});
	applyOutline();
	initResize();
	$("#btn-darkmode").addEventListener("click", toggleDark);
	$("#btn-outline").addEventListener("click", toggleOutline);
	$("#btn-sidebar").addEventListener("click", () => toggleSidebar());
	$("#sidebar-backdrop").addEventListener("click", () => toggleSidebar(false));
}
