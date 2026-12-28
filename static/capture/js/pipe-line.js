// One line, many fields: "- Name | Key: value | Key: value". The food files are
// edited by this app, by hand, and by the morning run, so reading is tolerant
// and a write touches only the line it changes.

const SEP = " | ";
const BULLET = /^-(?:\s+\[[ xX]\])?\s*/;

// ---------- lines ----------

// Only the first colon splits, so a value may hold one.
const keyOf = (part) => part.slice(0, Math.max(part.indexOf(":"), 0)).trim().toLowerCase();
const valueOf = (part) => part.slice(part.indexOf(":") + 1).trim();

// `heads` is how many parts come before the fields: a staple has a name, a
// meal has a slot and a name.
export function parseLine(line, heads = 1) {
  const parts = line.split(SEP);
  parts[0] = parts[0].replace(BULLET, "");
  const fields = {};
  for (const part of parts.slice(heads)) fields[keyOf(part)] ??= valueOf(part);
  return { heads: parts.slice(0, heads).map((p) => p.trim()), fields };
}

// Sets fields where they are, or at the end when the line does not have them
// yet. An empty value takes the field out.
export function withFields(line, fields) {
  let parts = line.split(SEP);
  for (const [key, value] of Object.entries(fields)) {
    const isKey = (part, i) => i > 0 && keyOf(part) === key.toLowerCase();
    const at = parts.findIndex(isKey);
    if (!value) parts = parts.filter((part, i) => !isKey(part, i));
    else if (at === -1) parts.push(`${key}: ${value}`);
    else parts[at] = `${key}: ${value}`;
  }
  return parts.join(SEP);
}

export function withName(line, name) {
  const [head, ...rest] = line.split(SEP);
  return [head.match(BULLET)[0] + name, ...rest].join(SEP);
}

// Typed text must not break the format: a pipe or a newline starts a new field
// or a new line.
export function oneLine(text) {
  return String(text ?? "").replace(/[\r\n|]+/g, " ").replace(/\s+/g, " ").trim();
}

export function needName(text) {
  const name = oneLine(text);
  if (!name) throw new Error("Give it a name");
  return name;
}

// ---------- files ----------

export const sameText = (a, b) => (a || "").toLowerCase() === b.toLowerCase();

// Every line with the "## " heading it sits under, null before the first one.
// HTML comments are left out: the format examples live there.
export function outline(md) {
  const out = [];
  let heading = null;
  let inComment = false;
  md.split("\n").forEach((line, at) => {
    if (inComment || line.trimStart().startsWith("<!--")) {
      inComment = !line.includes("-->");
      return;
    }
    const m = line.match(/^## +(.+?)\s*$/);
    if (m) heading = m[1];
    out.push({ line, at, heading, isHeading: !!m });
  });
  return out;
}

export function bulletsUnder(md, heading) {
  return outline(md).filter((l) => sameText(l.heading, heading) && l.line.startsWith("- "));
}

// The one place that decides a line is stale. `section` limits the search to
// one heading.
export function findLine(md, line, section) {
  const hit = outline(md).find((l) => l.line === line && (!section || sameText(l.heading, section)));
  if (!hit) throw new Error("That item changed. Refresh and try again.");
  return hit;
}

function splice(md, at, remove, ...added) {
  const lines = md.split("\n");
  lines.splice(at, remove, ...added);
  return lines.join("\n");
}

export function replaceLine(md, line, next, section) {
  return splice(md, findLine(md, line, section).at, 1, next);
}

export function removeLine(md, line, section) {
  return splice(md, findLine(md, line, section).at, 1);
}

export function insertAfter(md, at, line) {
  return splice(md, at + 1, 0, line);
}

const headingAt = (md, heading) => outline(md).find((l) => l.isHeading && sameText(l.heading, heading))?.at ?? -1;

function addHeading(md, heading, before) {
  const at = before ? headingAt(md, before) : -1;
  if (at !== -1) return splice(md, at, 0, `## ${heading}`, "");
  const gap = !md || md.endsWith("\n\n") ? "" : md.endsWith("\n") ? "\n" : "\n\n";
  return `${md}${gap}## ${heading}\n`;
}

// Puts a line first under its heading, one blank line below it. A missing
// heading is made in front of the `before` heading, else at the end.
export function insertUnder(md, heading, line, before) {
  const at = headingAt(md, heading);
  if (at === -1) return insertUnder(addHeading(md, heading, before), heading, line);
  const lines = md.split("\n");
  const hasGap = lines[at + 1]?.trim() === "";
  const top = hasGap ? at + 2 : at + 1;
  const next = lines[top];
  // Only another item may touch the new one. No next line is the end of the
  // file, where the empty string is the final newline.
  const needsGap = next === undefined || (next.trim() !== "" && !next.startsWith("- "));
  return splice(md, top, 0, ...(hasGap ? [] : [""]), line, ...(needsGap ? [""] : []));
}

// ---------- prices ----------

export const toCents = (n) => Math.round(n * 100) / 100;

export function parsePrice(text) {
  const m = String(text ?? "").match(/\d[\d,]*(?:\.\d+)?|\.\d+/);
  return m ? Number(m[0].replace(/,/g, "")) : null;
}

// "$5.49", "$40", or "" when there is no price.
export function formatPrice(price) {
  const n = parsePrice(price);
  if (n === null) return "";
  const dollars = toCents(n);
  return "$" + (Number.isInteger(dollars) ? dollars : dollars.toFixed(2));
}

export function costOf(items) {
  const priced = items.filter((i) => i.price !== null);
  return { cost: toCents(priced.reduce((sum, i) => sum + i.price, 0)), unpriced: items.length - priced.length };
}
