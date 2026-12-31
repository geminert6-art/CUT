import { commandCatalogue, filterCommands, rememberCommand, selectionIndex } from "./command-model.mjs";

let instance = 0;
const text = (doc, tag, className, value = "") => {
  const node = doc.createElement(tag);
  if (className) node.className = className;
  if (value) node.textContent = value;
  return node;
};

export function isEditable(node) {
  return !!node?.closest?.("input, textarea, select, [contenteditable]:not([contenteditable='false']), [role='textbox']");
}

/**
 * Mount an accessible, local command search deck. The host owns all project
 * state, command availability, and real action callbacks.
 *
 * getCommands(context) => [{id,label,category,description?,keywords?,shortcut?,
 *                          enabled?:boolean,disabledReason?}]
 * onCommand(id, freshContext) => void | Promise<void>
 */
export function mountCommandDeck(host, {
  getCommands,
  getContext = () => undefined,
  onCommand,
  onError = () => {},
  bindShortcut = true,
  title = "Command deck",
} = {}) {
  if (!host?.ownerDocument || !host.appendChild || typeof getCommands !== "function" ||
      typeof getContext !== "function" || typeof onCommand !== "function" || typeof onError !== "function")
    throw new TypeError("Command deck requires a mounted host and command callbacks");

  const doc = host.ownerDocument, prefix = "cut-deck-" + (++instance), scope = new AbortController();
  const listen = (where, name, fn) => where.addEventListener(name, fn, { signal: scope.signal });
  const dialog = text(doc, "dialog", "cut-deck-dialog");
  dialog.dataset.cutCommandDeck = "";
  dialog.setAttribute("aria-labelledby", prefix + "-title");
  dialog.setAttribute("aria-describedby", prefix + "-description");

  const header = text(doc, "header", "cut-deck-header");
  const eyebrow = text(doc, "p", "cut-deck-eyebrow", "CUT / WORKFLOW");
  const heading = text(doc, "h2", "cut-deck-title", title);
  heading.id = prefix + "-title";
  const subtitle = text(doc, "p", "cut-deck-description", "Find actions available in the current edit.");
  subtitle.id = prefix + "-description";
  const headcopy = text(doc, "div", "cut-deck-headcopy");
  headcopy.append(eyebrow, heading, subtitle);
  const closeButton = text(doc, "button", "cut-deck-close", "×");
  closeButton.type = "button";
  closeButton.setAttribute("aria-label", "Close command deck");
  header.append(headcopy, closeButton);

  const searchWrap = text(doc, "div", "cut-deck-search-wrap");
  const icon = text(doc, "span", "cut-deck-search-icon", "⌕");
  icon.setAttribute("aria-hidden", "true");
  const search = text(doc, "input", "cut-deck-search");
  search.type = "search";
  search.maxLength = 160;
  search.placeholder = "Search actions, tools, shortcuts…";
  search.autocomplete = "off";
  search.spellcheck = false;
  search.setAttribute("autocapitalize", "off");
  search.setAttribute("role", "combobox");
  search.setAttribute("aria-label", "Search available commands");
  search.setAttribute("aria-autocomplete", "list");
  search.setAttribute("aria-haspopup", "listbox");
  search.setAttribute("aria-controls", prefix + "-results");
  search.setAttribute("aria-expanded", "false");
  searchWrap.append(icon, search);

  const count = text(doc, "div", "cut-deck-count");
  count.setAttribute("aria-live", "polite");
  count.setAttribute("aria-atomic", "true");
  const results = text(doc, "div", "cut-deck-results");
  results.id = prefix + "-results";
  results.setAttribute("role", "listbox");
  results.setAttribute("aria-label", "Available commands");
  const empty = text(doc, "div", "cut-deck-empty");
  empty.hidden = true;
  const notice = text(doc, "p", "cut-deck-notice");
  notice.setAttribute("role", "status");
  notice.setAttribute("aria-live", "polite");
  notice.hidden = true;
  const footer = text(doc, "footer", "cut-deck-footer");
  const keys = text(doc, "div", "cut-deck-keys");
  for (const [key, label] of [["↑ ↓", "Navigate"], ["↵", "Run"], ["Esc", "Close"]]) {
    const item = text(doc, "span", "cut-deck-key-pair");
    const kbd = text(doc, "kbd", "", key);
    item.append(kbd, text(doc, "span", "", label));
    keys.appendChild(item);
  }
  const touch = text(doc, "span", "cut-deck-touch-hint", "Tap an available command to run it");
  footer.append(keys, touch, text(doc, "span", "cut-deck-private", "Local • no network"));
  dialog.append(header, searchWrap, count, results, empty, notice, footer);
  host.appendChild(dialog);

  let catalogue = [], rows = [], activeId = null, recent = [], restoreFocus = null;
  let closed = false, running = false, disabledNotice = false;
  let buttons = new Map();
  const notify = message => {
    notice.textContent = message || "";
    notice.hidden = !message;
    disabledNotice = false;
  };
  const report = error => {
    try { onError(error); } catch { /* host error hooks must not break the deck */ }
  };
  const snapshot = () => {
    const context = getContext();
    return { context, commands: commandCatalogue(getCommands(context)) };
  };

  function setActive(id, scroll = false) {
    activeId = id ?? null;
    let current = null;
    for (const [rowId, element] of buttons) {
      const selected = rowId === activeId;
      element.setAttribute("aria-selected", String(selected));
      if (selected) current = element;
    }
    if (current) {
      search.setAttribute("aria-activedescendant", current.id);
      if (scroll) current.scrollIntoView({ block: "nearest", inline: "nearest" });
    } else search.removeAttribute("aria-activedescendant");
    if (disabledNotice) notify("");
  }

  function render(preserve = true) {
    rows = filterCommands(catalogue, search.value, recent);
    const selected = selectionIndex(rows, preserve ? activeId : null);
    buttons = new Map();
    const fragment = doc.createDocumentFragment();
    rows.forEach((command, i) => {
      const row = text(doc, "button", "cut-deck-row");
      row.type = "button";
      row.tabIndex = -1;
      row.id = prefix + "-option-" + i;
      row.dataset.commandId = command.id;
      row.setAttribute("role", "option");
      row.setAttribute("aria-selected", "false");
      row.setAttribute("aria-disabled", String(!command.enabled));
      row.setAttribute("aria-label", [command.label, command.category, command.description,
        command.shortcut ? "Shortcut " + command.shortcut : "", command.disabledReason].filter(Boolean).join(". "));
      const content = text(doc, "span", "cut-deck-row-main");
      const firstLine = text(doc, "span", "cut-deck-row-label", command.label);
      const desc = text(doc, "span", "cut-deck-row-detail", command.description || command.category);
      content.append(firstLine, desc);
      if (!command.enabled)
        content.appendChild(text(doc, "span", "cut-deck-row-reason", command.disabledReason));
      const side = text(doc, "span", "cut-deck-row-side");
      side.appendChild(text(doc, "span", "cut-deck-category", command.category));
      if (command.shortcut) side.appendChild(text(doc, "kbd", "cut-deck-shortcut", command.shortcut));
      row.append(content, side);
      buttons.set(command.id, row);
      fragment.appendChild(row);
    });
    results.replaceChildren(fragment);
    const usable = rows.filter(c => c.enabled).length;
    count.textContent = rows.length
      ? rows.length + (rows.length === 1 ? " command" : " commands") + " · " + usable + " available"
      : "No matching commands";
    empty.hidden = rows.length > 0;
    results.hidden = rows.length === 0;
    search.setAttribute("aria-expanded", String(dialog.open && rows.length > 0));
    if (!rows.length) empty.textContent = search.value.trim()
      ? "Try a tool name, action or shortcut."
      : "There are no commands for this workspace yet.";
    setActive(rows[selected]?.id);
  }

  function refresh() {
    if (closed) return false;
    try {
      catalogue = snapshot().commands;
      render();
      return true;
    } catch (error) {
      catalogue = [];
      render(false);
      notify("Could not load available commands.");
      report(error);
      return false;
    }
  }

  function open() {
    if (closed || running || dialog.open) return false;
    if (!dialog.isConnected || typeof dialog.showModal !== "function") return false;
    // Do not steal an existing modal's focus or editor keyboard interaction.
    if (doc.querySelector("dialog[open]")) return false;
    restoreFocus = doc.activeElement;
    search.value = "";
    activeId = null;
    notify("");
    refresh();
    try { dialog.showModal(); } catch (error) {
      restoreFocus = null; report(error); return false;
    }
    search.setAttribute("aria-expanded", String(rows.length > 0));
    search.focus({ preventScroll: true });
    return true;
  }

  function close(restore = true) {
    if (!dialog.open) return false;
    const previous = restoreFocus;
    restoreFocus = null;
    search.setAttribute("aria-expanded", "false");
    dialog.close();
    if (restore && previous?.isConnected && typeof previous.focus === "function")
      previous.focus({ preventScroll: true });
    return true;
  }

  function invoke(id) {
    if (closed || running || !dialog.open || !id) return false;
    let current;
    try { current = snapshot(); }
    catch (error) { report(error); notify("Could not refresh this command."); return false; }
    catalogue = current.commands;
    const command = catalogue.find(row => row.id === id);
    if (!command || !command.enabled) {
      render();
      notify(command?.disabledReason || "That command is no longer available.");
      disabledNotice = true;
      return false;
    }
    // Close and return focus before invoking the genuine host action. A host
    // may open a different dialog or request a picker using this user gesture.
    const previous = restoreFocus;
    close();
    running = true;
    try {
      const outcome = onCommand(command.id, current.context);
      recent = rememberCommand(recent, command.id);
      if (outcome && typeof outcome.then === "function")
        Promise.resolve(outcome).catch(report).finally(() => { running = false; });
      else running = false;
    } catch (error) {
      running = false;
      report(error);
      if (open()) {
        restoreFocus = previous;
        notify("The command could not complete. Review the workspace and try again.");
      }
      return false;
    }
    return true;
  }

  listen(search, "input", () => { notify(""); render(false); });
  listen(search, "keydown", event => {
    if (event.isComposing || event.altKey || event.metaKey || event.ctrlKey) return;
    // Search inputs may consume the first Escape to clear their text rather
    // than dispatching dialog.cancel. Make dismissal explicit and predictable.
    if (event.key === "Escape") { event.preventDefault(); close(); return; }
    let direction = null, step = 1;
    if (event.key === "ArrowDown") direction = "next";
    if (event.key === "ArrowUp") direction = "previous";
    if (event.key === "PageDown") { direction = "next"; step = 7; }
    if (event.key === "PageUp") { direction = "previous"; step = 7; }
    if (direction) {
      event.preventDefault();
      setActive(rows[selectionIndex(rows, activeId, direction, step)]?.id, true);
    } else if (event.key === "Enter") {
      event.preventDefault();
      if (!event.repeat) invoke(activeId);
    }
  });
  listen(results, "pointerdown", event => {
    if (event.pointerType === "mouse" && event.target.closest?.("[data-command-id]"))
      event.preventDefault(); // keyboard focus remains on the combobox
  });
  listen(results, "click", event => {
    const row = event.target.closest?.("[data-command-id]");
    if (!row || !results.contains(row)) return;
    setActive(row.dataset.commandId);
    if (!invoke(row.dataset.commandId) && dialog.open) search.focus({ preventScroll: true });
  });
  listen(closeButton, "click", () => close());
  listen(dialog, "cancel", event => { event.preventDefault(); close(); });
  listen(dialog, "close", () => {
    // A host may close its own dialog via DOM APIs; synchronize focus state.
    // Ignore an asynchronous close event if the deck has since reopened.
    if (dialog.open) return;
    search.setAttribute("aria-expanded", "false");
    const previous = restoreFocus; restoreFocus = null;
    if (previous?.isConnected && typeof previous.focus === "function")
      previous.focus({ preventScroll: true });
  });
  if (bindShortcut) listen(doc, "keydown", event => {
    if (event.defaultPrevented || event.isComposing || event.repeat || event.altKey ||
        event.shiftKey || !(event.ctrlKey || event.metaKey) || event.key.toLowerCase() !== "k" ||
        isEditable(event.target)) return;
    if (dialog.open) { event.preventDefault(); search.focus(); }
    else if (open()) event.preventDefault();
  });

  return Object.freeze({
    open, close, refresh,
    get isOpen() { return dialog.open; },
    destroy() {
      if (closed) return;
      close();
      closed = true;
      scope.abort();
      dialog.remove();
      catalogue = []; rows = []; recent = []; buttons.clear();
    },
  });
}
