document.addEventListener('DOMContentLoaded', onLoad);

// Flat index of all nodes for wiki-link resolution
let nodeIndex = [];
let currentContent = "";
let savedContent = "";
let currentPath = "";
let currentMeta = null;
let editing = false;
let allTags = [];
let tagsModified = false;
let savedMeta = null;

let searchDebounceTimer = null;
let searchActiveIndex = -1;
let lastSearchResults = [];
let lastSearchFacets = {};
let activeSearchFilters = new Set();
let lastSaveTime = 0;
let sseRefreshTimer = null;

function onLoad(event) {
	document.getElementById("btn-edit").addEventListener("click", toggleEditor);
	document.getElementById("btn-save").addEventListener("click", saveNode);
	document.getElementById("editor").addEventListener("input", onEditorInput);
	document.getElementById("btn-darkmode").addEventListener("click", toggleDarkMode);
	document.getElementById("btn-outline").addEventListener("click", toggleOutline);
	applyOutlineVisibility();
	document.getElementById("btn-frontmatter").addEventListener("click", toggleFrontmatter);
	document.getElementById("btn-add-field").addEventListener("click", () => addFrontmatterRow("", ""));
	initResizeHandle();
	initSearch();
	initTreeKeyboard();

	document.addEventListener("keydown", (e) => {
		if ((e.metaKey || e.ctrlKey) && e.key === "s") {
			e.preventDefault();
			const btnSave = document.getElementById("btn-save");
			if (!btnSave.classList.contains("hidden") && !btnSave.disabled) {
				saveNode();
			}
		}
		// ⌘E / Ctrl+E: Edit, or back to View. With unsaved edits it does
		// nothing, so a stray keystroke never throws work away: save with ⌘S
		// or click Cancel.
		if ((e.metaKey || e.ctrlKey) && !e.shiftKey && !e.altKey && e.key.toLowerCase() === "e") {
			e.preventDefault();
			const btnEdit = document.getElementById("btn-edit");
			const searchOpen = !document.getElementById("search-backdrop").classList.contains("hidden");
			if (!currentPath || btnEdit.classList.contains("hidden") || searchOpen) return;
			if (hasUnsavedChanges()) {
				btnEdit.animate([{ transform: "translateX(0)" }, { transform: "translateX(-3px)" }, { transform: "translateX(3px)" }, { transform: "translateX(0)" }], { duration: 200 });
				return;
			}
			toggleEditor();
		}
	});

	// Restore dark mode preference (system default unless overridden)
	applyDarkMode();
	window.matchMedia("(prefers-color-scheme: dark)").addEventListener("change", () => {
		if (localStorage.getItem("darkMode") === null) applyDarkMode();
	});

	fetchAllTags();
	fetchTree()
		.then(tree => {
			nodeIndex = flattenNodes(tree);
			setupWikiLinks();
			renderTree(tree);
			const lastPath = localStorage.getItem("currentNode");
			const hasLastNode = lastPath && nodeIndex.some(n => n.path === lastPath);
			if (hasLastNode) {
				loadNode(lastPath).then(() => {
					if (location.hash.length > 1) scrollToAnchor(location.hash.slice(1));
				});
			} else if (tree.nodes && tree.nodes.length > 0) {
				loadNode(tree.nodes[0].path);
			}
		})
		.catch(error => {
			console.log("fetch failed", error)
		});

	connectSSE();
}

function onEditorInput() {
	const editor = document.getElementById("editor");
	const hasChanges = editor.value !== savedContent || getFrontmatterChanged();
	document.getElementById("btn-save").disabled = !hasChanges;
	setEditLabel(hasChanges ? "Cancel" : "View");
	styleEditButton(hasChanges ? "cancel" : "view");
	updateOutline(editor.value);
}

function toggleEditor() {
	const viewer = document.getElementById("viewer");
	const editorWrapper = document.getElementById("editor-wrapper");
	const editor = document.getElementById("editor");
	const btnEdit = document.getElementById("btn-edit");
	const btnSave = document.getElementById("btn-save");

	editing = !editing;

	if (editing) {
		editor.value = currentContent;
		loadFrontmatterEditor();
		viewer.classList.add("hidden");
		editorWrapper.classList.remove("hidden");
		btnSave.classList.remove("hidden");
		btnSave.disabled = true;
		setEditLabel("View");
		styleEditButton("view");
		editor.focus();
	} else {
		currentContent = savedContent;
		viewer.innerHTML = "";
		renderTags(viewer, currentMeta);
		const article = document.createElement("div");
		article.innerHTML = marked.parse(currentContent);
		assignHeadingIds(article);
		prepareDiagrams(article);
		viewer.appendChild(article);
		hljs.highlightAll();
		renderDiagrams(article);
		attachLinkHandlers();
		updateOutline(currentContent);
		editorWrapper.classList.add("hidden");
		resetFrontmatterPanel();
		btnSave.classList.add("hidden");
		viewer.classList.remove("hidden");
		setEditLabel("Edit");
		styleEditButton("edit");
	}
}

async function saveNode() {
	let content, meta;

	if (editing) {
		const editor = document.getElementById("editor");
		content = editor.value;
		meta = collectFrontmatter();
	} else {
		content = currentContent;
		meta = currentMeta || {};
	}

	const response = await fetch('/api/update?node=' + encodeURIComponent(currentPath), {
		method: 'PUT',
		headers: { 'Content-Type': 'application/json' },
		body: JSON.stringify({ content: content, meta: meta })
	});

	if (!response.ok) {
		console.log("save failed", response.status);
		return;
	}

	savedContent = content;
	currentContent = content;
	currentMeta = Object.keys(meta).length > 0 ? meta : null;
	savedMeta = currentMeta ? { ...currentMeta } : null;
	tagsModified = false;

	if (editing) {
		editing = true;
		toggleEditor();
	} else {
		document.getElementById("btn-save").classList.add("hidden");
	}

	lastSaveTime = Date.now();
	fetchAllTags();
	refreshTree();
}

async function fetchTree() {
	const response = await fetch('/api/all');
	if (!response.ok) {
		const message = `An error has occured: ${response.status}`;
		throw new Error(message);
	}

	const tree = await response.json();
	return tree;
}

// Recursively collect all nodes from the folder tree
function flattenNodes(folder) {
	let result = [];
	if (folder.nodes != null) {
		for (const node of folder.nodes) {
			result.push(node);
		}
	}
	if (folder.folders != null) {
		for (const sub of folder.folders) {
			result = result.concat(flattenNodes(sub));
		}
	}
	return result;
}

// Resolve a wiki-link name to a node path
function resolveWikiLink(name) {
	const lower = name.toLowerCase();
	for (const node of nodeIndex) {
		if (node.title.toLowerCase() === lower) {
			return node.path;
		}
	}
	// Try matching filename without extension
	for (const node of nodeIndex) {
		const filename = node.path.split("/").pop().replace(/\.md$/, "");
		if (filename.toLowerCase() === lower) {
			return node.path;
		}
	}
	return null;
}

// Register a marked extension for [[wiki-links]]
function setupWikiLinks() {
	const wikiLink = {
		name: 'wikiLink',
		level: 'inline',
		start(src) {
			return src.indexOf('[[');
		},
		tokenizer(src) {
			const match = src.match(/^\[\[([^\]]+)\]\]/);
			if (match) {
				return {
					type: 'wikiLink',
					raw: match[0],
					text: match[1].trim()
				};
			}
		},
		renderer(token) {
			const path = resolveWikiLink(token.text);
			if (path) {
				return `<a class="wiki-link" data-path="${path}">${token.text}</a>`;
			}
			return `<a class="wiki-link broken">${token.text}</a>`;
		}
	};
	marked.use({ breaks: true, extensions: [wikiLink] });
}

async function refreshTree() {
	const openIds = new Set();
	document.querySelectorAll(".tree input[type='checkbox']:checked").forEach(cb => {
		openIds.add(cb.id);
	});

	const tree = await fetchTree();
	nodeIndex = flattenNodes(tree);
	renderTree(tree);

	openIds.forEach(id => {
		const cb = document.getElementById(id);
		if (cb) cb.checked = true;
	});
}

// --- Live updates (server-sent events from the file watcher) ---

let serverBootId = null;
let pendingChangedDocs = new Set();

function connectSSE() {
	const evtSource = new EventSource('/api/events');

	// Sent on every (re)connect. A different boot id means zwiki was restarted
	// (e.g. by air during `make develop`), so reload to pick up the new UI.
	evtSource.addEventListener('hello', e => {
		const { boot } = JSON.parse(e.data);
		if (serverBootId && boot !== serverBootId) {
			if (hasUnsavedChanges()) {
				showDiskNotice("zwiki was restarted. Reload the page to get the latest version (your unsaved edits would be lost).",
					"Reload page", () => location.reload());
			} else {
				location.reload();
			}
		}
		serverBootId = boot;
	});

	evtSource.addEventListener('tree-changed', e => {
		const { paths } = parseEventData(e);
		paths.forEach(p => pendingChangedDocs.add(p));

		clearTimeout(sseRefreshTimer);
		sseRefreshTimer = setTimeout(() => {
			const changed = pendingChangedDocs;
			pendingChangedDocs = new Set();
			refreshTreeFromSSE(changed);
		}, 200);
	});

	evtSource.addEventListener('assets-changed', e => {
		const { paths } = parseEventData(e);
		refreshAssets(paths);
	});

	evtSource.onerror = () => {
		console.log('SSE connection lost, will auto-reconnect');
	};
}

function parseEventData(e) {
	try {
		const data = JSON.parse(e.data);
		return { paths: Array.isArray(data.paths) ? data.paths : [] };
	} catch (_) {
		return { paths: [] };
	}
}

async function refreshTreeFromSSE(changedDocs) {
	const selectedPath = currentPath;

	// Our own saves already refresh the tree
	if (Date.now() - lastSaveTime >= 1000) {
		await refreshTree();
	}

	if (selectedPath) {
		const stillExists = nodeIndex.some(n => n.path === selectedPath);
		if (stillExists) {
			revealInTree(selectedPath);
			if (changedDocs.has(selectedPath)) {
				await reloadCurrentNodeFromDisk();
			}
		} else if (!editing) {
			document.getElementById("content-title").innerText = "File removed";
			document.getElementById("viewer").innerHTML =
				"<p>The file you were viewing was removed or renamed.</p>";
			currentPath = "";
		}
	}

	fetchAllTags();
}

function hasUnsavedChanges() {
	if (!editing) return false;
	return document.getElementById("editor").value !== savedContent || getFrontmatterChanged();
}

function sameMeta(a, b) {
	const ka = Object.keys(a || {}), kb = Object.keys(b || {});
	return ka.length === kb.length && ka.every(k => String(a[k]) === String((b || {})[k]));
}

// The open document changed on disk: re-render it, keeping the scroll position.
// While editing, never overwrite the editor; offer a reload instead.
async function reloadCurrentNodeFromDisk() {
	const path = currentPath;
	const response = await fetch('/api/get?node=' + encodeURIComponent(path));
	if (!response.ok || path !== currentPath) return;
	const node = await response.json();

	// Nothing new (typically the echo of our own save)
	if (node.data.content === savedContent && sameMeta(node.data.meta, savedMeta)) return;

	if (editing) {
		showDiskNotice("This note was changed outside zwiki.",
			hasUnsavedChanges() ? "Discard my edits and reload" : "Reload",
			() => loadNode(path));
		return;
	}

	const viewer = document.getElementById("viewer");
	const scrollTop = viewer.scrollTop;
	await loadNode(path);
	viewer.scrollTop = scrollTop;
}

// Images and other embedded files changed on disk: reload just those elements.
function refreshAssets(paths) {
	if (paths.length === 0) return;
	const changed = new Set(paths);
	const stamp = Date.now();
	const viewer = document.getElementById("viewer");

	viewer.querySelectorAll("img[src], source[src], video[src], audio[src], iframe[src], embed[src], object[data]").forEach(el => {
		const attr = el.tagName === "OBJECT" ? "data" : "src";
		let url;
		try { url = new URL(el.getAttribute(attr), location.href); } catch (_) { return; }
		if (url.origin !== location.origin) return;

		let pathname = url.pathname;
		try { pathname = decodeURIComponent(pathname); } catch (_) {}
		if (!changed.has(pathname)) return;

		url.searchParams.set("v", stamp);
		el.setAttribute(attr, url.pathname + url.search + url.hash);
	});
}

function showDiskNotice(text, actionLabel, action) {
	const notice = document.getElementById("disk-notice");
	document.getElementById("disk-notice-text").innerText = text;
	const btn = document.getElementById("disk-notice-action");
	btn.innerText = actionLabel;
	btn.onclick = () => { hideDiskNotice(); action(); };
	document.getElementById("disk-notice-dismiss").onclick = hideDiskNotice;
	notice.classList.remove("hidden");
}

function hideDiskNotice() {
	document.getElementById("disk-notice").classList.add("hidden");
}

function renderTree(tree) {
	const rootNode = document.getElementById("tree");

	for (let index = 0; index < rootNode.children.length; index++) {
		const child = rootNode.children[index];
		rootNode.removeChild(child);
	}

	renderTreeElement(rootNode, tree, "");
}

function setFolderOpen(checkbox, open) {
	checkbox.checked = open;
	const label = checkbox.nextElementSibling;
	if (label) label.setAttribute("aria-expanded", String(open));
}

// Keyboard use of the sidebar tree. Tab/Shift+Tab move through the visible
// rows; Enter or Space opens a note or toggles a folder; arrow keys work like
// a Finder sidebar (Up/Down move, Right opens a folder, Left closes it or goes
// to the parent folder).
function initTreeKeyboard() {
	const tree = document.getElementById("tree");
	tree.setAttribute("role", "tree");

	const visibleRows = () => [...tree.querySelectorAll("li > label, li > span[data-path]")]
		.filter(el => el.offsetParent !== null);

	tree.addEventListener("keydown", e => {
		const row = e.target.closest("li > label, li > span[data-path]");
		if (!row || e.metaKey || e.ctrlKey || e.altKey) return;
		const isFolder = row.tagName === "LABEL";
		const checkbox = isFolder ? row.previousElementSibling : null;

		switch (e.key) {
		case "Enter":
		case " ":
			e.preventDefault();
			row.click();
			break;
		case "ArrowDown":
		case "ArrowUp": {
			e.preventDefault();
			const rows = visibleRows();
			const next = rows[rows.indexOf(row) + (e.key === "ArrowDown" ? 1 : -1)];
			if (next) next.focus();
			break;
		}
		case "ArrowRight":
			if (!isFolder) break;
			e.preventDefault();
			if (!checkbox.checked) setFolderOpen(checkbox, true);
			else {
				const first = row.parentElement.querySelector(":scope > ul > li > label, :scope > ul > li > span");
				if (first) first.focus();
			}
			break;
		case "ArrowLeft": {
			e.preventDefault();
			if (isFolder && checkbox.checked) {
				setFolderOpen(checkbox, false);
				break;
			}
			const parentLabel = row.parentElement.parentElement.closest("li")?.querySelector(":scope > label");
			if (parentLabel) parentLabel.focus();
			break;
		}
		}
	});
}

function renderTreeElement(rootElement, rootFolder, parentPath) {
	const ul = document.createElement("ul");

	for (let index = 0; index < rootFolder.folders.length; index++) {
		const folder = rootFolder.folders[index];
		const folderPath = parentPath + "/" + folder.name;
		const li = document.createElement("li");

		const checkbox = document.createElement("input");
		const label = document.createElement("label");

		checkbox.type = "checkbox";
		checkbox.id = "folder:" + folderPath;
		checkbox.tabIndex = -1;
		label.tabIndex = 0;
		label.setAttribute("role", "treeitem");
		label.setAttribute("aria-expanded", "false");
		checkbox.addEventListener("change", () => label.setAttribute("aria-expanded", String(checkbox.checked)));

		const folderIcon = document.createElement("span");
		folderIcon.className = "folder-icon";
		label.appendChild(folderIcon);
		label.appendChild(document.createTextNode(folder.name));

		// Toggle checkbox on left-click only (no htmlFor, so right-click won't toggle)
		label.addEventListener("click", function(e) {
			e.preventDefault();
			setFolderOpen(checkbox, !checkbox.checked);
		});

		label.addEventListener("contextmenu", function(e) {
			e.preventDefault();
			e.stopPropagation();
			showContextMenu(e, "folder", folderPath, folder);
		});

		li.appendChild(checkbox);
		li.appendChild(label);

		renderTreeElement(li, folder, folderPath);
		ul.appendChild(li);
	}

	if (rootFolder.nodes != null) {
		for (let fileIndex = 0; fileIndex < rootFolder.nodes.length; fileIndex++) {
			const node = rootFolder.nodes[fileIndex];
			const li = document.createElement("li");
			const span = document.createElement("span");
			span.innerText = treeLabel(node);
			span.title = node.title;
			span.setAttribute("data-path", node.path);
			span.tabIndex = 0;
			span.setAttribute("role", "treeitem");
			span.addEventListener("click", function(){
				document.querySelectorAll(".tree li > span.active").forEach(el => el.classList.remove("active"));
				span.classList.add("active");
				loadNode(node.path);
				if (window.innerWidth < 768) toggleSidebar();
			});
			span.addEventListener("contextmenu", function(e) {
				e.preventDefault();
				e.stopPropagation();
				showContextMenu(e, "node", node.path);
			});
			li.appendChild(span);
			ul.appendChild(li);
		}
	}

	rootElement.appendChild(ul);

	return ul;
}

async function loadNode(path) {
	hideDiskNotice();
	const response = await fetch('/api/get?node=' + encodeURIComponent(path));
	if (!response.ok) {
		const message = `An error has occured: ${response.status}`;
		throw new Error(message);
	}

	const node = await response.json();

	// Update title
	const titleEl = document.getElementById("content-title");
	const filename = path.split("/").pop().replace(/\.md$/, "");
	titleEl.innerText = node.data.title || filename;

	// Store raw content and render
	currentPath = path;
	localStorage.setItem("currentNode", path);
	currentContent = node.data.content;
	savedContent = node.data.content;
	currentMeta = node.data.meta;
	savedMeta = currentMeta ? { ...currentMeta } : null;
	tagsModified = false;
	const viewer = document.getElementById("viewer");

	// Reset to viewer mode
	editing = false;
	viewer.innerHTML = "";
	renderTags(viewer, node.data.meta);
	const article = document.createElement("div");
	article.innerHTML = marked.parse(currentContent);
	assignHeadingIds(article);
	prepareDiagrams(article);
	viewer.appendChild(article);
	hljs.highlightAll();
	renderDiagrams(article);
	viewer.classList.remove("hidden");
	// A newly opened note starts at the top. Callers that want another
	// position (disk reload, #anchor links) scroll after loadNode resolves.
	viewer.scrollTop = 0;
	document.getElementById("outline").scrollTop = 0;
	document.getElementById("editor-wrapper").classList.add("hidden");
	resetFrontmatterPanel();
	setEditLabel("Edit");
	styleEditButton("edit");
	document.getElementById("btn-save").classList.add("hidden");

	document.getElementById("btn-edit").classList.remove("hidden");
	document.getElementById("outline").classList.remove("hidden");
	attachLinkHandlers();
	updateOutline(currentContent);
	revealInTree(path);
}

function revealInTree(path) {
	document.querySelectorAll(".tree li > span.active").forEach(el => el.classList.remove("active"));

	const span = document.querySelector(`.tree li > span[data-path="${CSS.escape(path)}"]`);
	if (!span) return;

	span.classList.add("active");

	// Expand parent folders by checking their checkboxes
	let el = span.closest("li");
	while (el) {
		const parent = el.parentElement?.closest("li");
		if (parent) {
			const checkbox = parent.querySelector(":scope > input[type='checkbox']");
			if (checkbox) setFolderOpen(checkbox, true);
		}
		el = parent;
	}

	span.scrollIntoView({ block: "nearest" });
}

function updateOutline(markdown) {
	const container = document.getElementById("outline");
	container.innerHTML = "";

	const outline = parseOutlineFromMarkdown(markdown);
	if (outline.length === 0) {
		return;
	}

	const title = document.createElement("div");
	title.className = "outline-title";
	title.innerText = "On this page";
	container.appendChild(title);

	container.appendChild(buildOutlineList(outline));
}

function parseOutlineFromMarkdown(markdown) {
	const flat = [];
	const lines = markdown.split("\n");

	let fence = null;
	for (const line of lines) {
		// Skip fenced code blocks, where "# ..." is a comment, not a heading
		const fenceMatch = line.match(/^\s{0,3}(`{3,}|~{3,})/);
		if (fenceMatch) {
			if (!fence) fence = fenceMatch[1];
			else if (fenceMatch[1][0] === fence[0] && fenceMatch[1].length >= fence.length) fence = null;
			continue;
		}
		if (fence) continue;

		const match = line.match(/^(#{1,6})\s+(.+)/);
		if (!match) continue;
		flat.push({
			level: match[1].length,
			text: headingText(match[2]),
			children: []
		});
	}

	// Build nested tree
	const root = [];
	const stack = [];

	for (const entry of flat) {
		while (stack.length > 0 && stack[stack.length - 1].level >= entry.level) {
			stack.pop();
		}
		if (stack.length === 0) {
			root.push(entry);
			stack.push(entry);
		} else {
			stack[stack.length - 1].children.push(entry);
			stack.push(entry);
		}
	}

	return root;
}

// Plain text of a markdown heading, as it appears once rendered:
// "`POST /api` **x**" -> "POST /api x". Trailing closing #'s are dropped.
function headingText(markdown) {
	const div = document.createElement("div");
	div.innerHTML = marked.parseInline(markdown.replace(/\s+#+\s*$/, "").trim());
	return div.textContent.trim();
}

function buildOutlineList(entries) {
	const ul = document.createElement("ul");
	for (const entry of entries) {
		const li = document.createElement("li");
		const a = document.createElement("a");
		a.innerText = entry.text;
		a.addEventListener("click", () => {
			const viewer = document.getElementById("viewer");
			const headings = viewer.querySelectorAll("h1, h2, h3, h4, h5, h6");
			for (const h of headings) {
				if (h.textContent === entry.text) {
					h.scrollIntoView({ behavior: "smooth" });
					break;
				}
			}
		});
		li.appendChild(a);
		if (entry.children && entry.children.length > 0) {
			li.appendChild(buildOutlineList(entry.children));
		}
		ul.appendChild(li);
	}
	return ul;
}

async function fetchAllTags() {
	const response = await fetch("/api/tags");
	if (response.ok) {
		const data = await response.json();
		allTags = data.tags || [];
	}
}

function renderTags(container, meta) {
	const tagsEl = document.createElement("div");
	tagsEl.id = "content-tags";
	tagsEl.className = "flex flex-wrap items-center gap-1.5 mb-4";

	const currentTags = getCurrentTags(meta);
	for (const tag of currentTags) {
		tagsEl.appendChild(createTagChip(tag));
	}

	tagsEl.appendChild(createTagInput());
	container.appendChild(tagsEl);
}

function getCurrentTags(meta) {
	if (!meta || !meta.tags) return [];
	return meta.tags.split(",").map(t => t.trim()).filter(t => t !== "");
}

function createTagChip(tag) {
	const span = document.createElement("span");
	span.className = "tag-chip";

	const text = document.createElement("span");
	text.className = "tag-chip-text";
	text.textContent = tag;
	text.addEventListener("click", () => searchByTag(tag));
	span.appendChild(text);

	const removeBtn = document.createElement("span");
	removeBtn.className = "tag-chip-remove";
	removeBtn.innerHTML = "&times;";
	removeBtn.addEventListener("click", (e) => {
		e.stopPropagation();
		removeTag(tag);
	});
	span.appendChild(removeBtn);

	return span;
}

function createTagInput() {
	const wrapper = document.createElement("div");
	wrapper.className = "tag-input-wrapper";

	const input = document.createElement("input");
	input.type = "text";
	input.id = "tag-input";
	input.placeholder = "Add tag...";
	input.className = "tag-input";
	input.autocomplete = "off";

	const dropdown = document.createElement("div");
	dropdown.id = "tag-dropdown";
	dropdown.className = "tag-dropdown hidden";

	input.addEventListener("input", () => {
		tagDropdownIndex = -1;
		const val = input.value.trim().toLowerCase();
		dropdown.innerHTML = "";
		if (!val) {
			dropdown.classList.add("hidden");
			return;
		}
		const currentTags = getCurrentTags(currentMeta);
		const matches = allTags.filter(t =>
			t.toLowerCase().includes(val) && !currentTags.includes(t)
		);
		if (matches.length === 0) {
			dropdown.classList.add("hidden");
			return;
		}
		for (const match of matches) {
			const item = document.createElement("div");
			item.className = "tag-dropdown-item";
			item.textContent = match;
			item.addEventListener("mousedown", (e) => {
				e.preventDefault();
				addTag(match);
				input.value = "";
				dropdown.classList.add("hidden");
			});
			dropdown.appendChild(item);
		}
		dropdown.classList.remove("hidden");
	});

	let tagDropdownIndex = -1;

	input.addEventListener("keydown", (e) => {
		const items = dropdown.querySelectorAll(".tag-dropdown-item");
		if (e.key === "ArrowDown") {
			e.preventDefault();
			tagDropdownIndex = Math.min(tagDropdownIndex + 1, items.length - 1);
			updateTagDropdownActive(items, tagDropdownIndex);
		} else if (e.key === "ArrowUp") {
			e.preventDefault();
			tagDropdownIndex = Math.max(tagDropdownIndex - 1, -1);
			updateTagDropdownActive(items, tagDropdownIndex);
		} else if (e.key === "Enter") {
			e.preventDefault();
			if (tagDropdownIndex >= 0 && items[tagDropdownIndex]) {
				addTag(items[tagDropdownIndex].textContent);
			} else {
				const val = input.value.trim();
				if (val) addTag(val);
			}
			input.value = "";
			dropdown.classList.add("hidden");
			tagDropdownIndex = -1;
		} else if (e.key === "Escape") {
			input.value = "";
			dropdown.classList.add("hidden");
			tagDropdownIndex = -1;
		}
	});

	input.addEventListener("blur", () => {
		dropdown.classList.add("hidden");
	});

	wrapper.appendChild(input);
	wrapper.appendChild(dropdown);
	return wrapper;
}

function updateTagDropdownActive(items, activeIndex) {
	items.forEach((el, i) => {
		el.classList.toggle("active", i === activeIndex);
	});
	if (items[activeIndex]) {
		items[activeIndex].scrollIntoView({ block: "nearest" });
	}
}

function addTag(tag) {
	const currentTags = getCurrentTags(currentMeta);
	if (currentTags.includes(tag)) return;
	currentTags.push(tag);
	updateMetaTags(currentTags);
}

function removeTag(tag) {
	const currentTags = getCurrentTags(currentMeta).filter(t => t !== tag);
	updateMetaTags(currentTags);
}

function updateMetaTags(tags) {
	if (!currentMeta) currentMeta = {};
	if (tags.length > 0) {
		currentMeta.tags = tags.join(", ");
	} else {
		delete currentMeta.tags;
	}
	tagsModified = true;

	// Re-render tags in viewer
	const container = document.getElementById("content-tags");
	if (container) {
		container.innerHTML = "";
		for (const tag of tags) {
			container.appendChild(createTagChip(tag));
		}
		container.appendChild(createTagInput());
	}

	// Show save button
	const btnSave = document.getElementById("btn-save");
	btnSave.classList.remove("hidden");
	btnSave.disabled = false;
}

function searchByTag(tag) {
	const lower = tag.toLowerCase();
	const matches = nodeIndex.filter(node => {
		if (!node.meta || !node.meta.tags) return false;
		const tags = node.meta.tags.split(",").map(t => t.trim().toLowerCase());
		return tags.includes(lower);
	});

	// Update header
	document.getElementById("content-title").innerText = "Tag: " + tag;

	// Hide editor, outline, show viewer
	const viewer = document.getElementById("viewer");
	editing = false;
	document.getElementById("editor-wrapper").classList.add("hidden");
	resetFrontmatterPanel();
	viewer.classList.remove("hidden");
	setEditLabel("Edit");
	styleEditButton("edit");
	document.getElementById("btn-save").classList.add("hidden");
	document.getElementById("btn-edit").classList.add("hidden");
	document.getElementById("outline").innerHTML = "";
	document.getElementById("outline").classList.add("hidden");

	// Render results
	viewer.innerHTML = "";

	if (matches.length === 0) {
		viewer.innerHTML = "<p>No documents found with this tag.</p>";
		return;
	}

	const heading = document.createElement("h1");
	heading.innerText = matches.length + " document" + (matches.length !== 1 ? "s" : "") + " tagged \"" + tag + "\"";
	viewer.appendChild(heading);

	const list = document.createElement("ul");
	for (const node of matches) {
		const li = document.createElement("li");
		const a = document.createElement("a");
		a.innerText = node.title;
		a.href = "#";
		a.addEventListener("click", e => {
			e.preventDefault();
			loadNode(node.path);
			if (window.innerWidth < 768) toggleSidebar();
		});
		li.appendChild(a);

		if (node.meta && node.meta.tags) {
			const tagList = document.createElement("span");
			tagList.className = "search-result-tags";
			tagList.innerText = node.meta.tags;
			li.appendChild(tagList);
		}

		list.appendChild(li);
	}
	viewer.appendChild(list);
}

// Sets the Edit button's text without dropping its ⌘E hint.
function setEditLabel(text) {
	document.querySelector("#btn-edit .btn-label").textContent = text;
	// ⌘E doesn't discard edits, so don't advertise it on Cancel.
	document.querySelector("#btn-edit kbd").classList.toggle("hidden", text === "Cancel");
}

function styleEditButton(mode) {
	const btn = document.getElementById("btn-edit");
	btn.classList.toggle("btn-destructive", mode === "cancel");
	btn.classList.toggle("btn-secondary", mode !== "cancel");
}

function resetFrontmatterPanel() {
	document.getElementById("frontmatter-panel").classList.add("hidden");
	document.getElementById("frontmatter-fields").innerHTML = "";
	document.getElementById("icon-fm-open").classList.remove("hidden");
	document.getElementById("icon-fm-close").classList.add("hidden");
}

function toggleFrontmatter() {
	const panel = document.getElementById("frontmatter-panel");
	panel.classList.toggle("hidden");
	const isOpen = !panel.classList.contains("hidden");
	document.getElementById("icon-fm-open").classList.toggle("hidden", isOpen);
	document.getElementById("icon-fm-close").classList.toggle("hidden", !isOpen);
	if (isOpen) {
		document.querySelector("#frontmatter-fields input")?.focus();
	}
}

function loadFrontmatterEditor() {
	const container = document.getElementById("frontmatter-fields");
	container.innerHTML = "";
	if (!currentMeta) return;
	for (const [key, value] of Object.entries(currentMeta)) {
		addFrontmatterRow(key, value);
	}
}

function addFrontmatterRow(key, value) {
	const container = document.getElementById("frontmatter-fields");
	const row = document.createElement("div");
	row.className = "flex items-center gap-2";

	const keyInput = document.createElement("input");
	keyInput.type = "text";
	keyInput.value = key;
	keyInput.placeholder = "key";
	keyInput.className = "fm-input fm-key";

	const valueInput = document.createElement("input");
	valueInput.type = "text";
	valueInput.value = value;
	valueInput.placeholder = "value";
	valueInput.className = "fm-input fm-value";

	const removeBtn = document.createElement("button");
	removeBtn.className = "fm-remove flex-none";
	removeBtn.title = "Remove field";
	removeBtn.innerHTML = '<svg class="w-4 h-4" fill="none" stroke="currentColor" stroke-width="2" viewBox="0 0 24 24"><path stroke-linecap="round" stroke-linejoin="round" d="M19 7l-.867 12.142A2 2 0 0116.138 21H7.862a2 2 0 01-1.995-1.858L5 7m5 4v6m4-6v6m1-10V4a1 1 0 00-1-1h-4a1 1 0 00-1 1v3M4 7h16"/></svg>';
	removeBtn.addEventListener("click", () => {
		row.remove();
		onFrontmatterChange();
	});

	keyInput.addEventListener("input", onFrontmatterChange);
	valueInput.addEventListener("input", onFrontmatterChange);

	row.appendChild(keyInput);
	row.appendChild(valueInput);
	row.appendChild(removeBtn);
	container.appendChild(row);
}

function onFrontmatterChange() {
	const rows = document.getElementById("frontmatter-fields").children;
	const hasChanges = document.getElementById("editor").value !== savedContent || getFrontmatterChanged();
	document.getElementById("btn-save").disabled = !hasChanges;
	setEditLabel(hasChanges ? "Cancel" : "View");
	styleEditButton(hasChanges ? "cancel" : "view");
}

function getFrontmatterChanged() {
	const meta = collectFrontmatter();
	if (!currentMeta && Object.keys(meta).length === 0) return false;
	if (!currentMeta) return Object.keys(meta).length > 0;
	const origKeys = Object.keys(currentMeta);
	const newKeys = Object.keys(meta);
	if (origKeys.length !== newKeys.length) return true;
	for (const key of origKeys) {
		if (meta[key] !== currentMeta[key]) return true;
	}
	return false;
}

function collectFrontmatter() {
	const rows = document.getElementById("frontmatter-fields").children;
	const meta = {};
	for (const row of rows) {
		const inputs = row.querySelectorAll("input");
		const key = inputs[0].value.trim();
		const value = inputs[1].value.trim();
		if (key) meta[key] = value;
	}
	return meta;
}

function initResizeHandle() {
	const handle = document.getElementById("resize-handle");
	const toc = document.getElementById("toc");
	let dragging = false;

	handle.addEventListener("mousedown", (e) => {
		e.preventDefault();
		dragging = true;
		document.body.style.cursor = "col-resize";
		document.body.style.userSelect = "none";
	});

	document.addEventListener("mousemove", (e) => {
		if (!dragging) return;
		const width = Math.max(150, Math.min(e.clientX, 600));
		toc.style.width = width + "px";
	});

	document.addEventListener("mouseup", () => {
		if (!dragging) return;
		dragging = false;
		document.body.style.cursor = "";
		document.body.style.userSelect = "";
	});
}

function applyDarkMode() {
	const stored = localStorage.getItem("darkMode");
	const isDark = stored !== null ? stored === "true" : window.matchMedia("(prefers-color-scheme: dark)").matches;
	document.documentElement.classList.toggle("dark", isDark);
	document.getElementById("icon-sun").classList.toggle("hidden", !isDark);
	document.getElementById("icon-moon").classList.toggle("hidden", isDark);
	syncHljsTheme(isDark);
	renderDiagrams(document.getElementById("viewer"));
}

// The outline panel's visibility is a user preference, separate from the
// "hidden" class that loadNode/tag views use to show or hide it per page.
function applyOutlineVisibility() {
	const visible = localStorage.getItem("outlineVisible") !== "false";
	document.documentElement.classList.toggle("outline-collapsed", !visible);
	const btn = document.getElementById("btn-outline");
	btn.setAttribute("aria-pressed", String(visible));
	btn.title = visible ? "Hide outline" : "Show outline";
}

function toggleOutline() {
	const visible = localStorage.getItem("outlineVisible") !== "false";
	localStorage.setItem("outlineVisible", String(!visible));
	applyOutlineVisibility();
}

function toggleSidebar() {
	const toc = document.getElementById("toc");
	const backdrop = document.getElementById("sidebar-backdrop");
	const isOpen = toc.classList.contains("sidebar-open");
	toc.classList.toggle("sidebar-open", !isOpen);
	backdrop.classList.toggle("hidden", isOpen);
}

function toggleDarkMode() {
	const isDark = document.documentElement.classList.toggle("dark");
	localStorage.setItem("darkMode", isDark);
	document.getElementById("icon-sun").classList.toggle("hidden", !isDark);
	document.getElementById("icon-moon").classList.toggle("hidden", isDark);
	syncHljsTheme(isDark);
	renderDiagrams(document.getElementById("viewer"));
}

function syncHljsTheme(isDark) {
	document.getElementById("hljs-light").media = isDark ? "none" : "all";
	document.getElementById("hljs-dark").media = isDark ? "all" : "none";
}

function initSearch() {
	document.addEventListener("keydown", (e) => {
		if ((e.metaKey || e.ctrlKey) && e.key === "k") {
			e.preventDefault();
			openSearch();
		}
		if (e.key === "Escape") {
			closeSearch();
		}
	});

	const input = document.getElementById("search-input");
	input.addEventListener("input", () => {
		clearTimeout(searchDebounceTimer);
		searchDebounceTimer = setTimeout(() => performSearch(input.value.trim()), 200);
	});

	input.addEventListener("keydown", (e) => {
		const items = document.querySelectorAll("#search-results .search-item");
		if (e.key === "ArrowDown") {
			e.preventDefault();
			searchActiveIndex = Math.min(searchActiveIndex + 1, items.length - 1);
			updateSearchActive(items);
		} else if (e.key === "ArrowUp") {
			e.preventDefault();
			searchActiveIndex = Math.max(searchActiveIndex - 1, 0);
			updateSearchActive(items);
		} else if (e.key === "Enter" && searchActiveIndex >= 0 && items[searchActiveIndex]) {
			e.preventDefault();
			items[searchActiveIndex].click();
		}
	});
}

function openSearch() {
	const backdrop = document.getElementById("search-backdrop");
	backdrop.classList.remove("hidden");
	const input = document.getElementById("search-input");
	input.value = "";
	document.getElementById("search-results").innerHTML = "";
	document.getElementById("search-facets").innerHTML = "";
	document.getElementById("search-facets").classList.add("hidden");
	searchActiveIndex = -1;
	lastSearchResults = [];
	lastSearchFacets = {};
	activeSearchFilters.clear();
	setTimeout(() => input.focus(), 50);
}

function closeSearch(e) {
	if (e && e.target !== document.getElementById("search-backdrop")) return;
	document.getElementById("search-backdrop").classList.add("hidden");
	document.getElementById("search-input").value = "";
	document.getElementById("search-results").innerHTML = "";
	document.getElementById("search-facets").innerHTML = "";
	document.getElementById("search-facets").classList.add("hidden");
	searchActiveIndex = -1;
	lastSearchResults = [];
	lastSearchFacets = {};
	activeSearchFilters.clear();
}

async function performSearch(query) {
	const resultsEl = document.getElementById("search-results");
	const facetsEl = document.getElementById("search-facets");

	if (!query) {
		resultsEl.innerHTML = "";
		facetsEl.innerHTML = "";
		facetsEl.classList.add("hidden");
		searchActiveIndex = -1;
		lastSearchResults = [];
		lastSearchFacets = {};
		activeSearchFilters.clear();
		return;
	}

	const response = await fetch("/api/search?q=" + encodeURIComponent(query));
	if (!response.ok) {
		resultsEl.innerHTML = '<div class="search-empty">Search failed</div>';
		return;
	}

	const data = await response.json();
	searchActiveIndex = -1;
	activeSearchFilters.clear();
	lastSearchResults = data.results || [];
	lastSearchFacets = (data.facets && data.facets.tags) ? data.facets.tags : [];

	renderSearchFacets();
	renderSearchResults();
}

function renderSearchFacets() {
	const facetsEl = document.getElementById("search-facets");
	facetsEl.innerHTML = "";

	if (lastSearchFacets.length === 0) {
		facetsEl.classList.add("hidden");
		return;
	}

	facetsEl.classList.remove("hidden");
	for (const facet of lastSearchFacets) {
		const chip = document.createElement("span");
		chip.className = "search-facet-chip" + (activeSearchFilters.has(facet.term) ? " active" : "");
		chip.textContent = facet.term + " (" + facet.count + ")";
		chip.addEventListener("click", () => {
			if (activeSearchFilters.has(facet.term)) {
				activeSearchFilters.delete(facet.term);
			} else {
				activeSearchFilters.add(facet.term);
			}
			renderSearchFacets();
			renderSearchResults();
		});
		facetsEl.appendChild(chip);
	}
}

function renderSearchResults() {
	const resultsEl = document.getElementById("search-results");
	searchActiveIndex = -1;

	let filtered = lastSearchResults;
	if (activeSearchFilters.size > 0) {
		filtered = lastSearchResults.filter(item => {
			if (!item.tags || item.tags.length === 0) return false;
			for (const f of activeSearchFilters) {
				if (!item.tags.includes(f)) return false;
			}
			return true;
		});
	}

	if (filtered.length === 0) {
		resultsEl.innerHTML = '<div class="search-empty">No results found</div>';
		return;
	}

	resultsEl.innerHTML = "";
	for (const item of filtered) {
		const div = document.createElement("div");
		div.className = "search-item";

		const title = document.createElement("div");
		title.className = "search-item-title";
		title.textContent = item.title || item.path;
		div.appendChild(title);

		if (item.fragments) {
			const frag = document.createElement("div");
			frag.className = "search-item-fragment";
			const text = Object.values(item.fragments).flat()[0];
			if (text) frag.innerHTML = text;
			div.appendChild(frag);
		}

		div.addEventListener("click", () => {
			closeSearch();
			loadNode(item.path);
		});

		resultsEl.appendChild(div);
	}
}

function updateSearchActive(items) {
	items.forEach((el, i) => {
		el.classList.toggle("active", i === searchActiveIndex);
	});
	if (items[searchActiveIndex]) {
		items[searchActiveIndex].scrollIntoView({ block: "nearest" });
	}
}

// --- Mermaid diagrams ---
// ```mermaid blocks are rendered to SVG by the server (go-mermaid, pure Go) and
// shown in an <img>, so nothing inside an SVG can run script. The source is kept
// on the <figure> so diagrams can be redrawn when the colour scheme changes.

// Swap mermaid code blocks for placeholders. Must run before hljs.highlightAll.
function prepareDiagrams(root) {
	root.querySelectorAll("pre > code.language-mermaid").forEach(code => {
		const figure = document.createElement("figure");
		figure.className = "diagram";
		figure.dataset.source = code.textContent;
		code.parentElement.replaceWith(figure);
	});
}

function renderDiagrams(root) {
	if (!root) return;
	root.querySelectorAll("figure.diagram").forEach(renderDiagram);
}

async function renderDiagram(figure) {
	const theme = document.documentElement.classList.contains("dark") ? "dark" : "light";
	if (figure.dataset.theme === theme) return;
	figure.dataset.theme = theme;
	figure.setAttribute("aria-busy", "true");

	let svgUrl = null, error = null;
	try {
		const response = await fetch("/api/diagram?theme=" + theme, {
			method: "POST",
			headers: { "Content-Type": "text/plain; charset=utf-8" },
			body: figure.dataset.source
		});
		if (response.ok) {
			svgUrl = URL.createObjectURL(await response.blob());
		} else {
			error = (await response.text()).trim() || `HTTP ${response.status}`;
		}
	} catch (err) {
		error = "Could not reach the zwiki server";
	}

	// A newer render (e.g. another theme toggle) has taken over
	if (figure.dataset.theme !== theme) {
		if (svgUrl) URL.revokeObjectURL(svgUrl);
		return;
	}
	figure.removeAttribute("aria-busy");

	if (figure.dataset.url) URL.revokeObjectURL(figure.dataset.url);
	delete figure.dataset.url;
	figure.classList.toggle("diagram-error", !!error);

	if (error) {
		// Show the source as a normal code block, with the reason underneath
		const pre = document.createElement("pre");
		const code = document.createElement("code");
		code.className = "hljs";
		code.textContent = figure.dataset.source;
		pre.appendChild(code);
		const message = document.createElement("figcaption");
		message.textContent = "Diagram could not be rendered: " + error;
		figure.replaceChildren(pre, message);
		return;
	}

	figure.dataset.url = svgUrl;
	const link = document.createElement("a");
	link.href = svgUrl;
	link.target = "_blank";
	link.rel = "noopener";
	link.title = "Open diagram at full size";
	const img = document.createElement("img");
	img.src = svgUrl;
	img.alt = firstLine(figure.dataset.source) + " diagram";
	link.appendChild(img);
	figure.replaceChildren(link);
}

function firstLine(text) {
	return (text.trim().split("\n")[0] || "Mermaid").trim();
}

// Sidebar label: frontmatter title, else filename (see treeLabel in nodes/filesystem.go).
// Search, tag lists and the header use node.title, which also falls back to the first heading.
function treeLabel(node) {
	const metaTitle = node.meta && node.meta.title && node.meta.title.trim();
	return metaTitle || node.path.split("/").pop().replace(/\.md$/, "");
}

// GitHub-style heading slug: "1. Syfte och omfattning" -> "1-syfte-och-omfattning"
function slugify(text) {
	return text.trim().toLowerCase()
		.replace(/[^\p{L}\p{N}\s_-]/gu, "")
		.replace(/\s/g, "-");
}

// marked v15 no longer emits heading ids, so in-document links like [x](#some-heading) need them added
function assignHeadingIds(root) {
	const seen = new Map();
	root.querySelectorAll("h1, h2, h3, h4, h5, h6").forEach(h => {
		const base = slugify(h.textContent);
		const count = seen.get(base) || 0;
		seen.set(base, count + 1);
		h.id = count === 0 ? base : `${base}-${count}`;
	});
}

function scrollToAnchor(anchor) {
	let id = anchor;
	try { id = decodeURIComponent(anchor); } catch (_) {}
	const viewer = document.getElementById("viewer");
	const target = viewer.querySelector(`[id="${CSS.escape(id)}"]`)
		|| viewer.querySelector(`[id="${CSS.escape(slugify(id))}"]`);
	if (!target) return false;
	target.scrollIntoView({ behavior: "smooth" });
	history.replaceState(null, "", "#" + target.id);
	return true;
}

// Resolve a markdown link like "other.md", "./sub/x.md#part", "../y.md" or "/adr/z.md"
// against the folder of the current document, the way GitHub and editors do.
// Node paths are root-relative with a leading slash, e.g. "/adr/adr.md".
function resolveDocLink(href, fromPath) {
	const base = new URL(fromPath || "/", "http://wiki");
	const url = new URL(href, base);
	let path = url.pathname;
	try { path = decodeURIComponent(path); } catch (_) {}
	const anchor = url.hash.length > 1 ? url.hash.slice(1) : "";

	// Prefer an exact match in the index; fall back to a case-insensitive one
	if (!nodeIndex.some(n => n.path === path)) {
		const lower = path.toLowerCase();
		const match = nodeIndex.find(n => n.path.toLowerCase() === lower);
		if (match) path = match.path;
	}
	return { path, anchor };
}

function attachLinkHandlers() {
	const viewer = document.getElementById("viewer");
	viewer.querySelectorAll("a").forEach(a => {
		const wikiPath = a.getAttribute("data-path");
		if (wikiPath) {
			a.addEventListener("click", e => {
				e.preventDefault();
				loadNode(wikiPath);
			});
			return;
		}

		const href = a.getAttribute("href");
		if (href && href.startsWith("#") && href.length > 1) {
			a.addEventListener("click", e => {
				e.preventDefault();
				scrollToAnchor(href.slice(1));
			});
		} else if (href && /\.md(#.*)?$/i.test(href) && !/^[a-z][a-z0-9+.-]*:/i.test(href)) {
			a.addEventListener("click", e => {
				e.preventDefault();
				const { path, anchor } = resolveDocLink(href, currentPath);
				loadNode(path)
					.then(() => {
						if (anchor) scrollToAnchor(anchor);
						else history.replaceState(null, "", location.pathname);
					})
					.catch(err => console.warn("Could not open linked document", href, "->", path, err));
			});
		} else if (href && (href.startsWith("http://") || href.startsWith("https://"))) {
			a.setAttribute("target", "_blank");
			a.setAttribute("rel", "noopener noreferrer");
		}
	});
}

// --- Context Menu ---

function showContextMenu(e, type, path, folderData) {
	const menu = document.getElementById("context-menu");
	const ul = menu.querySelector("ul");
	ul.innerHTML = "";

	const items = [];

	// "New" actions available on both folders and nodes
	const parentPath = type === "folder" ? path : path.substring(0, path.lastIndexOf("/"));
	items.push({ label: "New File", action: () => createFile(parentPath) });
	items.push({ label: "New Folder", action: () => createFolder(parentPath) });

	items.push({ separator: true });

	if (type === "node") {
		const filename = path.substring(path.lastIndexOf("/") + 1);
		items.push({ label: "Rename", action: () => renameFile(path, filename) });
		items.push({ label: "Delete", className: "danger", action: () => deleteFile(path) });
	} else {
		const folderName = path.substring(path.lastIndexOf("/") + 1);
		items.push({ label: "Rename", action: () => renameFolder(path, folderName) });
		items.push({ label: "Delete", className: "danger", action: () => deleteFolder(path, folderData) });
	}

	for (const item of items) {
		if (item.separator) {
			const sep = document.createElement("li");
			sep.className = "separator";
			ul.appendChild(sep);
			continue;
		}
		const li = document.createElement("li");
		li.textContent = item.label;
		if (item.className) li.className = item.className;
		li.addEventListener("click", () => {
			hideContextMenu();
			item.action();
		});
		ul.appendChild(li);
	}

	menu.classList.remove("hidden");

	// Position: ensure menu stays within viewport
	const menuRect = menu.getBoundingClientRect();
	let x = e.clientX;
	let y = e.clientY;
	if (x + menuRect.width > window.innerWidth) x = window.innerWidth - menuRect.width - 4;
	if (y + menuRect.height > window.innerHeight) y = window.innerHeight - menuRect.height - 4;
	menu.style.left = x + "px";
	menu.style.top = y + "px";
}

function hideContextMenu() {
	document.getElementById("context-menu").classList.add("hidden");
}

document.addEventListener("click", hideContextMenu);
document.addEventListener("keydown", function(e) {
	if (e.key === "Escape") hideContextMenu();
});

function countFolderFiles(folderData) {
	if (!folderData) return 0;
	let count = (folderData.nodes || []).length;
	for (const sub of (folderData.folders || [])) {
		count += countFolderFiles(sub);
	}
	return count;
}

async function createFile(parentPath) {
	const filename = prompt("Enter filename:");
	if (!filename || !filename.trim()) return;

	const response = await fetch("/api/create", {
		method: "POST",
		headers: { "Content-Type": "application/json" },
		body: JSON.stringify({ path: parentPath, filename: filename.trim() })
	});

	if (!response.ok) {
		const err = await response.json();
		alert("Failed to create file: " + (err.error || response.status));
		return;
	}

	const result = await response.json();
	lastSaveTime = Date.now();
	await refreshTree();
	if (result.path) {
		loadNode(result.path);
	}
}

async function createFolder(parentPath) {
	const name = prompt("Enter folder name:");
	if (!name || !name.trim()) return;

	const response = await fetch("/api/create-folder", {
		method: "POST",
		headers: { "Content-Type": "application/json" },
		body: JSON.stringify({ path: parentPath, name: name.trim() })
	});

	if (!response.ok) {
		const err = await response.json();
		alert("Failed to create folder: " + (err.error || response.status));
		return;
	}

	lastSaveTime = Date.now();
	await refreshTree();
}

async function renameFile(oldPath, currentName) {
	const baseName = currentName.replace(/\.md$/, "");
	const newName = prompt("Enter new filename:", baseName);
	if (!newName || !newName.trim() || newName.trim() === baseName) return;

	let newFilename = newName.trim();
	if (!newFilename.endsWith(".md")) newFilename += ".md";

	const dir = oldPath.substring(0, oldPath.lastIndexOf("/"));
	const newPath = dir + "/" + newFilename;

	const response = await fetch("/api/rename", {
		method: "PUT",
		headers: { "Content-Type": "application/json" },
		body: JSON.stringify({ oldPath, newPath })
	});

	if (!response.ok) {
		const err = await response.json();
		alert("Failed to rename file: " + (err.error || response.status));
		return;
	}

	lastSaveTime = Date.now();
	await refreshTree();
	if (currentPath === oldPath) {
		loadNode(newPath);
	}
}

async function deleteFile(path) {
	if (!confirm("Delete this file?")) return;

	const response = await fetch("/api/delete?node=" + encodeURIComponent(path), {
		method: "DELETE"
	});

	if (!response.ok) {
		const err = await response.json();
		alert("Failed to delete file: " + (err.error || response.status));
		return;
	}

	lastSaveTime = Date.now();
	await refreshTree();
	if (currentPath === path) {
		currentPath = "";
		document.getElementById("content-title").innerText = "File deleted";
		document.getElementById("viewer").innerHTML = "<p>The file has been deleted.</p>";
	}
}

async function renameFolder(oldPath, currentName) {
	const newName = prompt("Enter new folder name:", currentName);
	if (!newName || !newName.trim() || newName.trim() === currentName) return;

	const parentDir = oldPath.substring(0, oldPath.lastIndexOf("/"));
	const newPath = parentDir + "/" + newName.trim();

	const response = await fetch("/api/rename-folder", {
		method: "PUT",
		headers: { "Content-Type": "application/json" },
		body: JSON.stringify({ oldPath, newPath })
	});

	if (!response.ok) {
		const err = await response.json();
		alert("Failed to rename folder: " + (err.error || response.status));
		return;
	}

	lastSaveTime = Date.now();
	await refreshTree();

	// If currently viewing a file inside the renamed folder, update path
	if (currentPath && currentPath.startsWith(oldPath + "/")) {
		const newNodePath = newPath + currentPath.substring(oldPath.length);
		loadNode(newNodePath);
	}
}

async function deleteFolder(path, folderData) {
	const fileCount = countFolderFiles(folderData);
	if (fileCount > 0) {
		if (!confirm("This folder contains " + fileCount + " file" + (fileCount !== 1 ? "s" : "") + ". Delete anyway?")) return;
	} else {
		if (!confirm("Delete this empty folder?")) return;
	}

	const response = await fetch("/api/folder?path=" + encodeURIComponent(path), {
		method: "DELETE"
	});

	if (!response.ok) {
		const err = await response.json();
		alert("Failed to delete folder: " + (err.error || response.status));
		return;
	}

	lastSaveTime = Date.now();
	await refreshTree();

	// If currently viewing a file inside the deleted folder, clear viewer
	if (currentPath && currentPath.startsWith(path + "/")) {
		currentPath = "";
		document.getElementById("content-title").innerText = "Folder deleted";
		document.getElementById("viewer").innerHTML = "<p>The folder containing this file has been deleted.</p>";
	}
}
