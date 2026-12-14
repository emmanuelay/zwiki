// The parts of CodeMirror 6 zwiki uses, bundled into web/vendor/codemirror/codemirror.js.
// Rebuild with `make vendor-codemirror`.
export { EditorState, EditorSelection, Compartment, StateEffect, StateField, Prec } from "@codemirror/state";
export {
	EditorView, keymap, drawSelection, highlightActiveLine, highlightSpecialChars,
	placeholder, dropCursor, ViewPlugin, Decoration, hoverTooltip,
} from "@codemirror/view";
export { defaultKeymap, history, historyKeymap, indentWithTab } from "@codemirror/commands";
// markdownLanguage and the keymap without markdown(), which would pull in
// the HTML, CSS and JavaScript parsers (about 140 KB) for HTML in notes.
export { markdownLanguage, markdownKeymap, pasteURLAsLink } from "@codemirror/lang-markdown";
export { LanguageSupport, syntaxHighlighting, HighlightStyle, indentOnInput, bracketMatching, syntaxTree } from "@codemirror/language";
export { tags } from "@lezer/highlight";
export { autocompletion, completionKeymap, startCompletion, closeBrackets, closeBracketsKeymap } from "@codemirror/autocomplete";
export { search, searchKeymap, highlightSelectionMatches } from "@codemirror/search";
export { linter, forceLinting } from "@codemirror/lint";
