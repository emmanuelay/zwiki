// In-app replacements for prompt(), confirm() and alert(), built on <dialog>
// so they match the UI and don't block the page.

import { el } from "./dom.js";

function open({ title, message, input, options, buttons }) {
	return new Promise(resolve => {
		const field = input ? el("input", {
			type: "text", className: "dialog-input", value: input.value || "",
			placeholder: input.placeholder || "", autocomplete: "off", spellcheck: false,
		}) : null;
		let choice = null;

		const dialog = el("dialog", { className: "dialog" });
		const form = el("form", { method: "dialog" },
			el("h2", { className: "dialog-title" }, title),
			message ? el("p", { className: "dialog-message" }, message) : null,
			field,
			options?.length ? el("div", { className: "dialog-options" },
				options.map(o => el("button", {
					type: "button",
					className: "dialog-option",
					onclick: () => { choice = o.value; dialog.close(); },
				}, o.label))
			) : null,
			el("div", { className: "dialog-buttons" },
				buttons.map(b => el("button", {
					type: b.default ? "submit" : "button",
					className: "btn " + (b.className || "btn-secondary"),
					onclick: b.default ? null : () => { choice = b.value; dialog.close(); },
				}, b.label))
			),
		);
		form.addEventListener("submit", () => {
			choice = buttons.find(b => b.default)?.value ?? null;
		});
		dialog.append(form);
		dialog.addEventListener("close", () => {
			dialog.remove();
			if (input) resolve(choice === null ? null : field.value.trim());
			else resolve(choice);
		});
		document.body.append(dialog);
		dialog.showModal();
		if (field) {
			field.focus();
			field.select();
		}
	});
}

// Resolves to the entered text, or null when cancelled.
export function ask(title, { value = "", placeholder = "", ok = "OK", message = "" } = {}) {
	return open({
		title, message, input: { value, placeholder },
		buttons: [
			{ label: "Cancel", value: null },
			{ label: ok, value: true, default: true, className: "btn-primary" },
		],
	});
}

// Resolves to true when confirmed.
export async function confirmAction(title, message, { ok = "OK", danger = false } = {}) {
	const r = await open({
		title, message,
		buttons: [
			{ label: "Cancel", value: false },
			{ label: ok, value: true, default: true, className: danger ? "btn-destructive" : "btn-primary" },
		],
	});
	return r === true;
}

// Resolves to the value of the chosen button or option, or null for Escape.
// Options are listed one per row above the buttons, for longer lists.
export function choose(title, message, buttons, options) {
	return open({ title, message, buttons, options });
}

export function tell(title, message) {
	return open({ title, message, buttons: [{ label: "OK", value: true, default: true, className: "btn-primary" }] });
}
