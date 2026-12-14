// ```mermaid blocks are rendered to SVG by the server (go-mermaid, pure Go)
// and shown in an <img>, so nothing inside an SVG can run script. The source
// stays on the <figure> so diagrams can be redrawn when the theme changes.

import { api } from "./api.js";
import { el } from "./dom.js";
import { isDark } from "./theme.js";

// Swap mermaid code blocks for placeholders (before syntax highlighting).
export function prepareDiagrams(root) {
	root.querySelectorAll("pre > code.language-mermaid").forEach(code => {
		const figure = el("figure", { className: "diagram", dataset: { source: code.textContent } });
		code.parentElement.replaceWith(figure);
	});
}

export function renderDiagrams(root) {
	root?.querySelectorAll("figure.diagram").forEach(renderDiagram);
}

async function renderDiagram(figure) {
	const theme = isDark() ? "dark" : "light";
	if (figure.dataset.theme === theme) return;
	figure.dataset.theme = theme;
	figure.setAttribute("aria-busy", "true");

	let url = null, error = null;
	try {
		url = await api.diagram(figure.dataset.source, theme === "dark");
	} catch (err) {
		error = err.message;
	}

	// A newer render (another theme toggle) has taken over
	if (figure.dataset.theme !== theme) {
		if (url) URL.revokeObjectURL(url);
		return;
	}
	figure.removeAttribute("aria-busy");
	if (figure.dataset.url) URL.revokeObjectURL(figure.dataset.url);
	delete figure.dataset.url;
	figure.classList.toggle("diagram-error", !!error);

	if (error) {
		// Show the source as a code block, with the reason underneath
		figure.replaceChildren(
			el("pre", {}, el("code", { className: "hljs" }, figure.dataset.source)),
			el("figcaption", {}, "Diagram could not be rendered: " + error),
		);
		return;
	}
	figure.dataset.url = url;
	const first = figure.dataset.source.trim().split("\n")[0].trim() || "Mermaid";
	figure.replaceChildren(el("a", { href: url, target: "_blank", rel: "noopener", title: "Open diagram at full size" },
		el("img", { src: url, alt: first + " diagram" })));
}
