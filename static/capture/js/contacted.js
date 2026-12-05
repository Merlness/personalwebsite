// pulse/contacted.md: the shared "already handled" list. The Discord bot, the
// app, and any Claude session append one line per person per day:
//   - YYYY-MM-DD HH:MM | Full Name | how
// A note that starts with "skipped" means Merl chose not to reach the person
// today; every other note means he reached them.

const phoenix = new Intl.DateTimeFormat("sv-SE", {
  timeZone: "America/Phoenix",
  year: "numeric", month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", hour12: false,
});

// "2026-12-04 17:52" in Phoenix time.
export function phoenixStamp(now = new Date()) {
  return phoenix.format(now).replace(",", "");
}

const LINE = /^-\s+(\d{4}-\d{2}-\d{2})(?:\s+(\d{2}:\d{2}))?\s*\|\s*([^|]+?)\s*(?:\|\s*(.*?)\s*)?$/;

export function parseContacted(md, day) {
  const out = [];
  for (const line of (md || "").split(/\r?\n/)) {
    const m = line.match(LINE);
    if (!m || m[1] !== day) continue;
    const note = m[4] || "";
    out.push({ name: m[3], time: m[2] || "", note, skipped: /^skipped\b/i.test(note) });
  }
  return out;
}

const norm = (s) => s.toLowerCase().replace(/\s+/g, " ").trim();

// The line for one person today, or null when there is none.
export function contactFor(md, day, name) {
  const want = norm(name);
  return parseContacted(md, day).find((c) => norm(c.name) === want) || null;
}

function oneLine(s) {
  return String(s).replace(/[\r\n|]+/g, " ").replace(/\s+/g, " ").trim();
}

// Appends one line for this person, unless they already have one today. A
// second tap, a retry, or a stale read must not add a second receipt.
export function appendContact(md, { name, how, now = new Date() }) {
  const stamp = phoenixStamp(now);
  const day = stamp.slice(0, 10);
  if (contactFor(md, day, name)) return md;
  return (md || "").replace(/\s*$/, "") + `\n- ${stamp} | ${oneLine(name)} | ${oneLine(how)}\n`;
}
