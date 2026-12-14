// Small DOM helpers.

export const $ = (selector, root = document) => root.querySelector(selector);
export const $$ = (selector, root = document) => [...root.querySelectorAll(selector)];

// el("a", { className: "x", href: "#", onclick: fn }, "text", child...)
export function el(tag, props = {}, ...children) {
	const node = document.createElement(tag);
	for (const [key, value] of Object.entries(props || {})) {
		if (value === undefined || value === null || value === false) continue;
		if (key.startsWith("on") && typeof value === "function") {
			node.addEventListener(key.slice(2), value);
		} else if (key === "dataset") {
			Object.assign(node.dataset, value);
		} else if (key in node && key !== "list" && key !== "type") {
			node[key] = value;
		} else {
			node.setAttribute(key, value === true ? "" : value);
		}
	}
	for (const child of children.flat()) {
		if (child === null || child === undefined || child === false) continue;
		node.append(child instanceof Node ? child : String(child));
	}
	return node;
}

export function show(node, visible = true) {
	node.classList.toggle("hidden", !visible);
}

export function isMobile() {
	return window.matchMedia("(max-width: 767px)").matches;
}

export function noteName(path) {
	return path.split("/").pop().replace(/\.md$/i, "");
}

export function parentFolder(path) {
	return path.substring(0, path.lastIndexOf("/"));
}

// GitHub-style heading slug, as the server makes them
export function slugify(text) {
	return text.trim().toLowerCase()
		.replace(/[^\p{L}\p{N}\s_-]/gu, "")
		.replace(/\s/g, "-");
}

// A short shake: "can't do that right now"
export function shake(node) {
	node.animate([{ transform: "translateX(0)" }, { transform: "translateX(-3px)" },
		{ transform: "translateX(3px)" }, { transform: "translateX(0)" }], { duration: 200 });
}

// A short message at the bottom of the window that goes away by itself.
export function toast(text) {
	const node = el("div", { className: "toast", role: "status" }, text);
	document.body.append(node);
	setTimeout(() => node.classList.add("toast-out"), 2600);
	setTimeout(() => node.remove(), 3000);
}
