// Interactive workout card helpers: parse the plan into checkable items and
// write a dated entry straight into pulse/workout-ledger.md.

const EXERCISE_SECTION = /^(?:warm[- ]up|block [a-z]|finisher|cool[- ]down)(?:[,:].*)?$/i;
const WORKOUT_OPTIONS = /^(?:swap|home plan|adjustment)(?:[,:].*)?$/i;

// The original phone cards have a PLAN marker. Current cards start directly
// with named exercise sections and put substitutions after the main work.
export function parseWorkoutPlan(card) {
  const lines = card.split("\n");
  const marker = lines.findIndex((line) => line.trim() === "PLAN");
  const start = marker >= 0 ? marker : lines.findIndex((line) => EXERCISE_SECTION.test(line.trim()));
  if (start === -1) return { introduction: card.trim(), items: [], options: "" };

  const items = [];
  let group = "";
  let options = "";
  const firstExerciseLine = marker >= 0 ? start + 1 : start;
  for (let i = firstExerciseLine; i < lines.length; i++) {
    const line = lines[i].trim();
    if (line === "ACTUALS") break;
    if (line === "ADJUSTMENT" || (marker < 0 && WORKOUT_OPTIONS.test(line))) {
      const actuals = lines.findIndex((entry, index) => index > i && entry.trim() === "ACTUALS");
      options = lines.slice(i, actuals < 0 ? lines.length : actuals).join("\n").trim();
      break;
    }
    if (line.startsWith("- ")) {
      items.push({ group, text: line.slice(2).trim() });
    } else if (line.endsWith(":") || EXERCISE_SECTION.test(line)) {
      group = line;
    }
  }
  return { introduction: lines.slice(0, start).join("\n").trim(), items, options };
}

// One checklist line of the card, split for display: "A1. DB Bulgarian split
// squat, 3 x 8 to 12 each leg, 25 lb DBs, rest 60 to 90 seconds. Climb toward
// a clean 12." becomes a name, a scheme, a load, and a description.
const SCHEME = /\d+\s*x\s*\d|\b\d+(?:\s*to\s*\d+)?\s*(?:min|minutes|sec|seconds|reps)\b/i;
const LOAD = /\b\d+(?:\.\d+)?\s*(?:lb|lbs|kg)\b|\bbodyweight\b/i;

export function parseExercise(text) {
  const clean = text.replace(/^[A-Z]\d+\.\s+/, "").replace(/\*\*/g, "").trim();
  const stop = clean.search(/\.\s/);
  const head = stop >= 0 ? clean.slice(0, stop) : clean.replace(/\.$/, "");
  const tail = stop >= 0 ? clean.slice(stop + 1).trim() : "";
  const parts = head.split(/,\s*/);
  const name = parts.shift() || clean;
  let scheme = "", load = "";
  const rest = [];
  for (const p of parts) {
    if (!scheme && SCHEME.test(p)) scheme = p;
    else if (!load && LOAD.test(p)) load = p;
    else rest.push(p);
  }
  const description = [rest.join(", "), tail].filter(Boolean).map((s) => s.replace(/\.$/, "")).join(". ");
  return { name, scheme, load, description: description ? description + "." : "" };
}

// "Day 1, Absolute Force (week of 11/30, session 1)" -> "Day 1: Absolute Force"
export function dayLabel(activeDay) {
  const m = (activeDay || "").match(/Day\s*(\d+)[,:]?\s*([^(,.]+)/i);
  return m ? `Day ${m[1]}: ${m[2].trim()}` : (activeDay || "Workout").trim();
}

const cell = (s) => String(s || "").replace(/\|/g, "/").replace(/\s+/g, " ").trim();

// A dated pulse/workout-ledger.md entry in the ledger's own format.
export function buildLedgerEntry({ date, label, started, finished, minutes, rows, notes }) {
  const done = rows.filter((r) => r.done);
  const skipped = rows.filter((r) => !r.done);
  const timing = started && finished
    ? ` Started ${started}, finished ${finished}${minutes ? ` (${minutes} minutes)` : ""}.`
    : "";
  const out = [`## ${date} | ${label}`, "", `Source: phone app.${timing}`, ""];
  if (done.length) {
    out.push("| Exercise | Sets x Reps | Load | RPE | Notes |", "|---|---:|---|---:|---|");
    for (const r of done) out.push(`| ${cell(r.name)} | ${cell(r.scheme)} | ${cell(r.load)} |  |  |`);
    out.push("");
  }
  if (skipped.length) out.push(`Skipped: ${skipped.map((r) => cell(r.name)).join("; ")}.`, "");
  if (notes && notes.trim()) out.push(`Session notes: ${notes.trim().replace(/\s*\n\s*/g, " ")}`, "");
  return out.join("\n").replace(/\n+$/, "\n");
}

// Adds the entry at the end of the ledger. When the Discord bot already
// wrote a tap-only entry for this date, the app's fuller entry replaces it,
// so one session is never counted twice. Any other entry for the date (a
// volleyball game, say) is left alone.
export function upsertLedgerEntry(md, entry, date) {
  const lines = (md || "").split("\n");
  const start = lines.findIndex((l) => l.startsWith(`## ${date} | `));
  if (start >= 0) {
    let end = lines.findIndex((l, i) => i > start && /^## /.test(l));
    if (end < 0) end = lines.length;
    const block = lines.slice(start, end).join("\n");
    if (/Source: Discord tap/.test(block)) {
      const before = lines.slice(0, start).join("\n").replace(/\s*$/, "");
      const after = lines.slice(end).join("\n");
      return before + "\n\n" + entry + (after ? "\n" + after : "");
    }
    if (/Source: phone app/.test(block)) return md; // already logged from the app
  }
  return (md || "").replace(/\s*$/, "") + "\n\n" + entry;
}

function mondayOf(iso) {
  const d = new Date(iso + "T00:00:00Z");
  d.setUTCDate(d.getUTCDate() - ((d.getUTCDay() + 6) % 7));
  return d.toISOString().slice(0, 10);
}

// Full program sessions (Day 1 to Day 5) logged Monday through today.
export function weekSessions(ledgerMd, today) {
  const start = mondayOf(today);
  const days = new Set();
  for (const line of (ledgerMd || "").split("\n")) {
    const m = line.match(/^## (\d{4}-\d{2}-\d{2}) \| .*\bDay \d/);
    if (m && m[1] >= start && m[1] <= today) days.add(m[1]);
  }
  return days.size;
}

export function loggedOn(ledgerMd, date) {
  return (ledgerMd || "").split("\n").some((l) => l.startsWith(`## ${date} | `) && /\bDay \d/.test(l));
}
