// pulse/shopping.md: things to buy that are not in the food plan. The heading
// is the priority, and a bought item remembers its heading in a List field so
// that a wrong tap can be undone.

import {
  parseLine, withFields, withName, oneLine, needName,
  outline, sameText, findLine, replaceLine, removeLine, insertUnder,
  formatPrice, parsePrice,
} from "./pipe-line.js";
import { parseDate } from "./days.js";

export const PRIORITIES = ["Now", "Soon", "Eventually"];
const BOUGHT = "Bought";
const ITEM = /^- \[([ xX])\]\s+[^\s|]/;

// Anything that is not a priority counts as Soon, so an item filed under
// another heading still shows.
const priorityOf = (text) => PRIORITIES.find((p) => sameText(text, p)) || "Soon";

export function parseBuyList(md) {
  const list = { Now: [], Soon: [], Eventually: [], bought: [] };
  for (const { line, heading } of outline(md)) {
    const m = line.match(ITEM);
    if (!m) continue;
    const { heads: [name], fields } = parseLine(line);
    const open = m[1] === " ";
    const priority = priorityOf(open ? heading : fields.list);
    list[open ? priority : "bought"].push({
      line,
      name,
      price: parsePrice(fields.price),
      note: fields.note || "",
      added: parseDate(fields.added),
      bought: parseDate(fields.bought),
      priority,
    });
  }
  list.bought.sort((a, b) => (b.bought || "").localeCompare(a.bought || ""));
  return list;
}

const placeOpen = (md, priority, line) => insertUnder(md, priority, line, BOUGHT);

export function addItem(md, { name, priority, price, note }, today) {
  const line = withFields(`- [ ] ${needName(name)}`, {
    Price: formatPrice(price),
    Note: oneLine(note),
    Added: today,
    Source: "Casa app",
  });
  return placeOpen(md, priorityOf(priority), line);
}

export function updateItem(md, line, { name, priority, price, note }) {
  const from = priorityOf(findLine(md, line).heading);
  const to = priorityOf(priority);
  const saved = withFields(withName(line, needName(name)), { Price: formatPrice(price), Note: oneLine(note) });
  return from === to ? replaceLine(md, line, saved) : placeOpen(removeLine(md, line), to, saved);
}

export function buyItem(md, line, today) {
  const list = priorityOf(findLine(md, line).heading);
  const bought = withFields(line.replace("- [ ]", "- [x]"), { List: list, Bought: today });
  return insertUnder(removeLine(md, line), BOUGHT, bought);
}

export function unbuyItem(md, line) {
  const open = withFields(line.replace(/^- \[[xX]\]/, "- [ ]"), { List: "", Bought: "" });
  return placeOpen(removeLine(md, line), priorityOf(parseLine(line).fields.list), open);
}

export function deleteItem(md, line) {
  return removeLine(md, line);
}
