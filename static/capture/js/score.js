// The three numbers Merl's targets are written in, read from plain files with
// no model: people reached this week, full workouts this week, and money in
// this month.

import { parseContacted, phoenixStamp } from "./contacted.js";
import { weekSessions } from "./workout-log.js";

export const TARGETS = { peopleWeek: 25, peopleDay: 5, workoutsWeek: 3, workoutsIdeal: 4, moneyMonth: 4000 };

function addDays(iso, n) {
  const d = new Date(iso + "T00:00:00Z");
  d.setUTCDate(d.getUTCDate() + n);
  return d.toISOString().slice(0, 10);
}

export function mondayOf(iso) {
  const d = new Date(iso + "T00:00:00Z");
  return addDays(iso, -((d.getUTCDay() + 6) % 7));
}

// pulse/score.md: "- 2026-12-04 | people 2/5 sent, 1 skipped | workout full | money yes | lines no | normal"
const SCORE_LINE = /^- (\d{4}-\d{2}-\d{2}) \| people (\d+)\/(\d+) sent, (\d+) skipped \| workout ([^|]+?) \| money ([^|]+?) \|/;

export function parseScore(md) {
  const out = [];
  for (const line of (md || "").split(/\r?\n/)) {
    const m = line.match(SCORE_LINE);
    if (m) out.push({ day: m[1], sent: +m[2], total: +m[3], skipped: +m[4], workout: m[5], money: m[6] });
  }
  return out;
}

// pulse/money-log.md: "- 2026-12-04 15:04 | payment $2,000 | Ethos training"
// Only payments count toward the month. Proposals and invoices are actions.
const MONEY_LINE = /^- (\d{4}-\d{2}-\d{2})(?: \d{2}:\d{2})? \| (.+)$/;

export function parseMoney(md) {
  const out = [];
  for (const line of (md || "").split(/\r?\n/)) {
    const m = line.match(MONEY_LINE);
    if (!m) continue;
    const text = m[2].trim();
    const kind = (text.match(/^(proposal|invoice|payment)\b/i)?.[1] || "note").toLowerCase();
    const amount = Number((text.match(/\$\s?([\d,]+(?:\.\d+)?)/)?.[1] || "0").replace(/,/g, ""));
    out.push({ day: m[1], kind, amount, text });
  }
  return out;
}

export function moneyLine({ kind, amount, note, now = new Date() }) {
  const n = Number(String(amount || "").replace(/[$,\s]/g, ""));
  const dollars = n > 0 ? ` $${n.toLocaleString("en-US")}` : "";
  const clean = String(note || "").replace(/[\r\n|]+/g, " ").replace(/\s+/g, " ").trim();
  return `- ${phoenixStamp(now)} | ${kind}${dollars}${clean ? " | " + clean : ""}`;
}

export function appendMoney(md, line) {
  const base = (md || "").trim()
    ? md.replace(/\s*$/, "")
    : `---\ntags: [money-log, pulse]\ncreated: ${line.slice(2, 12)}\n---\n\n# Money Log\n\nNewest at the bottom. Written by the Discord assistant and the phone app.`;
  return base + "\n" + line + "\n";
}

// today is YYYY-MM-DD in Phoenix. score.md holds closed days only, so today's
// people come from contacted.md.
export function weekScore({ scoreMd, contactedMd, ledgerMd, moneyMd, today }) {
  const start = mondayOf(today);
  const days = parseScore(scoreMd).filter((d) => d.day >= start && d.day < today);
  const todayReached = parseContacted(contactedMd, today).filter((c) => !c.skipped).length;
  const peopleWeek = days.reduce((n, d) => n + d.sent, 0) + todayReached;
  const month = today.slice(0, 7);
  const money = parseMoney(moneyMd).filter((m) => m.day.startsWith(month));
  return {
    peopleToday: todayReached,
    peopleWeek,
    workoutsWeek: weekSessions(ledgerMd, today),
    moneyMonth: money.filter((m) => m.kind === "payment").reduce((n, m) => n + m.amount, 0),
    moneyActions: money,
    days,
  };
}
