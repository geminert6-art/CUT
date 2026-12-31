/**
 * CUT command deck: pure, local command catalogue and search.
 * No project content, file I/O, networking, persistent history, or execution.
 */
const MAX_COMMANDS = 250;
const MAX_QUERY = 160;
const MAX_KEYWORDS = 16;
const MAX_RECENT = 12;

export function searchText(value) {
  return typeof value === "string"
    ? value.normalize("NFKD").replace(/\p{M}/gu, "").toLocaleLowerCase("en")
        .replace(/\s+/gu, " ").trim()
    : "";
}

function field(value, name, max, required = false) {
  if (value == null && !required) return "";
  if (typeof value !== "string" || value.length > max ||
      (required && !value.trim()) || /[\p{Cc}\p{Cs}]/u.test(value)) {
    throw new TypeError("Invalid command " + name);
  }
  return value.trim();
}

/** Commands are host-provided descriptions, never executable code. */
export function commandCatalogue(raw) {
  if (!Array.isArray(raw) || raw.length > MAX_COMMANDS)
    throw new TypeError("Expected a bounded command array");
  const seen = new Set();
  return Object.freeze(raw.map(entry => {
    if (!entry || typeof entry !== "object") throw new TypeError("Invalid command");
    const id = field(entry.id, "id", 96, true);
    if (!/^[a-zA-Z0-9][a-zA-Z0-9._:-]*$/.test(id) || seen.has(id))
      throw new TypeError("Command ids must be unique and portable");
    seen.add(id);
    if (entry.enabled != null && typeof entry.enabled !== "boolean")
      throw new TypeError("Command enabled must be a boolean");
    const enabled = entry.enabled !== false;
    const keywords = entry.keywords ?? [];
    if (!Array.isArray(keywords) || keywords.length > MAX_KEYWORDS)
      throw new TypeError("Invalid command keywords");
    return Object.freeze({
      id,
      label: field(entry.label, "label", 100, true),
      category: field(entry.category ?? "General", "category", 48, true),
      description: field(entry.description, "description", 200),
      shortcut: field(entry.shortcut, "shortcut", 64),
      keywords: Object.freeze(keywords.map(x => field(x, "keyword", 48, true))),
      enabled,
      disabledReason: enabled ? "" : (
        field(entry.disabledReason, "disabledReason", 160) || "Unavailable in this context"
      )
    });
  }));
}

function scoreWord(token, value) {
  if (!value) return 0;
  if (value === token) return 100;
  if (value.startsWith(token)) return 88;
  const words = value.split(/[^\p{L}\p{N}]+/u).filter(Boolean);
  if (words.some(x => x === token)) return 83;
  if (words.some(x => x.startsWith(token))) return 72;
  if (value.includes(token)) return 51;
  // A restrained subsequence match permits familiar editor abbreviations
  // without promoting very loose matches above label/word/keyword hits.
  if (token.length < 3 || token.length > 24) return 0;
  let start = -1, last = -1, needle = 0;
  for (let i = 0; i < value.length && needle < token.length; i++) {
    if (value[i] === token[needle]) {
      if (start < 0) start = i;
      last = i;
      needle++;
    }
  }
  if (needle !== token.length || last - start + 1 > token.length * 3) return 0;
  return Math.max(8, 42 - 2 * ((last - start + 1) - token.length) - Math.min(start, 12));
}

/** Rank command metadata; never execute it. Disabled actions are discoverable. */
export function filterCommands(catalogue, query = "", recentIds = []) {
  const q = searchText(String(query ?? "").slice(0, MAX_QUERY));
  const tokens = q.split(" ").filter(Boolean).slice(0, 12);
  const recent = new Map([...new Set(recentIds)].slice(0, MAX_RECENT).map((id, i) => [id, i]));
  const scored = catalogue.flatMap((command, i) => {
    const label = searchText(command.label);
    const main = [label, searchText(command.id)];
    const aux = [searchText(command.category), searchText(command.shortcut),
      ...command.keywords.map(searchText), searchText(command.description)];
    let score = 0;
    for (const token of tokens) {
      const a = Math.max(...main.map((v, j) => scoreWord(token, v) * (j === 0 ? 1 : .78)));
      const b = Math.max(0, ...aux.map(v => scoreWord(token, v) * .71));
      const best = Math.max(a, b);
      if (best <= 0) return [];
      score += best;
    }
    if (q && label === q) score += 120;
    else if (q && label.startsWith(q)) score += 70;
    if (recent.has(command.id)) score += q ? 2 : 35 - recent.get(command.id) * 2;
    // Empty queries: actionable commands first, recent ones before stable host order.
    // Search: exact relevant disabled matches remain visible with their reason.
    if (command.enabled) score += q ? 2 : 15;
    return [{ command, score, i }];
  });
  scored.sort((x, y) => y.score - x.score || x.i - y.i);
  return scored.map(x => x.command);
}

export function rememberCommand(recentIds, id) {
  return [id, ...recentIds.filter(x => x !== id)].slice(0, MAX_RECENT);
}

/** A single deterministic navigation model for mouse, keys and touch. */
export function selectionIndex(rows, currentId, direction = "preserve", step = 1) {
  if (!rows.length) return -1;
  let index = rows.findIndex(x => x.id === currentId);
  if (index < 0) {
    index = rows.findIndex(x => x.enabled);
    if (index < 0) index = 0;
    return index;
  }
  if (direction === "next") return Math.min(rows.length - 1, index + Math.max(1, step));
  if (direction === "previous") return Math.max(0, index - Math.max(1, step));
  if (direction === "first") return 0;
  if (direction === "last") return rows.length - 1;
  return index;
}
