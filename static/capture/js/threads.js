// pulse/threads.md, the thread ledger the thread-keeper routine refreshes
// every morning: one row per Gmail thread with a real person on it. The app
// reads two tables to list everyone Merl still has to reach after the day's
// five: "I owe" (he owes a reply) and "They owe me" (a nudge may be due).

import { draftLink } from "./drafts.js";

function cells(line) {
  return line.split("|").slice(1, -1).map((c) => c.trim());
}

function tableRows(md, heading) {
  const lines = md.split(/\r?\n/);
  const start = lines.findIndex((l) => l.trim() === `## ${heading}`);
  if (start < 0) return [];
  const rows = [];
  let header = null;
  for (let i = start + 1; i < lines.length; i++) {
    const l = lines[i];
    if (/^## /.test(l)) break;
    if (!l.startsWith("|")) continue;
    const c = cells(l);
    if (!header) { header = c.map((h) => h.toLowerCase()); continue; }
    if (c.every((x) => /^-+:?$|^:?-+$/.test(x))) continue;
    const row = {};
    header.forEach((h, k) => { row[h] = c[k] || ""; });
    rows.push(row);
  }
  return rows;
}

const clean = (s) => s.replace(/`/g, "").replace(/\*\*/g, "").trim();

function toItem(row, owe) {
  const thread = (row.source || "").match(/`([0-9a-f]{12,20})`/)?.[1] || null;
  const days = Number.parseInt(row["days silent"], 10);
  return {
    name: clean(row.person || ""),
    org: clean(row.org || ""),
    what: clean(row[owe] || ""),
    days: Number.isFinite(days) ? days : null,
    draft: /^yes/i.test(row["draft exists"] || ""),
    // The thread keeper marks forwards and mass sends "low signal" and
    // writes "Nothing explicit" when there is no ask. They go last.
    low: /low signal|^nothing explicit/i.test(clean(row[owe] || "")),
    // The ledger's Draft exists cell often carries the draft id; with it the
    // link opens the draft itself, not just the thread.
    link: thread ? draftLink(thread, (row["draft exists"] || "").match(/\br-?\d{6,}\b/)?.[0] || null) : null,
  };
}

export function parseThreads(md) {
  return {
    owe: tableRows(md || "", "I owe").map((r) => toItem(r, "what i owe")).filter((x) => x.name),
    owed: tableRows(md || "", "They owe me").map((r) => toItem(r, "what they owe")).filter((x) => x.name),
  };
}

// Everyone after the day's five: real asks before low-signal rows, then
// freshest first, because a warm thread is the one most worth a reply today
// and anything past 45 days is written off anyway.
export function reachList(items, exclude = []) {
  const skip = new Set(exclude.map((n) => n.toLowerCase().trim()));
  return items
    .filter((x) => !skip.has(x.name.toLowerCase()))
    .sort((a, b) => (a.low - b.low) || ((a.days ?? 999) - (b.days ?? 999)));
}
