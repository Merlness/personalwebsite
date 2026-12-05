const phoenixDate = new Intl.DateTimeFormat("sv-SE", { timeZone: "America/Phoenix" });

export function briefDateToday(now = new Date()) {
  return phoenixDate.format(now);
}

// A pick line may end with a markdown link to the Gmail thread or draft, for
// example "... 1 day. [Gmail](https://mail.google.com/...)". Only Gmail links
// are kept: the brief is written from email, so a link is data the app does
// not follow anywhere else.
const TRAILING_LINK = /\s*\[[^\]]*\]\((https:\/\/[^)\s]+)\)\s*$/;

function splitLink(text) {
  const m = text.match(TRAILING_LINK);
  if (!m) return { text, link: null };
  const link = m[1].startsWith("https://mail.google.com/") ? m[1] : null;
  return { text: text.slice(0, m.index).trim(), link };
}

// First non-empty line under "## <name>", up to the next heading. Empty
// string when the section is missing, so older briefs still parse.
function firstLineOf(markdown, name) {
  const re = new RegExp(`^## ${name}[ \\t]*\\r?$`, "m");
  const rest = markdown.split(re, 2)[1];
  if (rest === undefined) return "";
  for (const line of rest.split(/\r?\n/)) {
    if (/^#{1,6}[ \t]+/.test(line)) break;
    if (line.trim()) return line.trim();
  }
  return "";
}

// "## Parked check" holds at most one line, written on Fridays:
// "**<the parked task's bold title>** — what changed." The title is how the
// app finds the task under "## Parked".
function parseParkedCheck(line) {
  const m = line.match(/^(?:[-*]\s+)?\*\*(.+?)\*\*\s*(?:[—–-]\s*)?(.*)$/);
  return m ? { title: m[1].trim(), why: m[2].trim() } : null;
}

export function parseDailyBrief(markdown) {
  const date = markdown.match(/^Date:\s*(\d{4}-\d{2}-\d{2})\b/m)?.[1];
  const today = markdown.split(/^## Today[ \t]*\r?$/m, 2)[1];
  if (!date || today === undefined) return null;

  const picks = [];
  for (const line of today.split(/\r?\n/)) {
    if (/^#{1,2}[ \t]+/.test(line)) break;
    const item = line.match(/^\s*\d+\.\s+\*\*(.+?)\*\*\s+[—–-]\s+(.+?)\s*$/);
    if (item) {
      const { text, link } = splitLink(item[2]);
      picks.push({ name: item[1], summary: text, link });
    }
    if (picks.length === 5) break;
  }
  return {
    date,
    picks,
    workout: firstLineOf(markdown, "Workout"),
    money: firstLineOf(markdown, "Money"),
    parkedCheck: parseParkedCheck(firstLineOf(markdown, "Parked check")),
  };
}
