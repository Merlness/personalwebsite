// The Merl vs Sara score, read from pulse/board.md. The live board is private,
// so a script copies it into that file; the score is worked out here, the same
// way the board does it.

import { parseLine, bulletsUnder, outline } from "./pipe-line.js";
import { mondayOf } from "./score.js";
import { parseDate } from "./days.js";

function parseSide(md, name) {
  const habits = bulletsUnder(md, name).map(({ line }) => {
    const { heads, fields } = parseLine(line);
    const done = Number(fields.done) || 0;
    const target = Math.max(1, Number(fields.target) || 1);
    const ratio = Math.min(1, done / target);
    return { name: heads[0], done, target, unit: fields.unit || "", pct: Math.round(ratio * 100), ratio };
  });
  const says = outline(md).find((l) => l.heading === name && l.line.startsWith("Says:"));
  // The side's score averages the unrounded ratios, so it matches the board's.
  const pct = habits.length ? Math.round((habits.reduce((n, h) => n + h.ratio, 0) / habits.length) * 100) : null;
  return {
    name,
    says: says ? says.line.slice("Says:".length).trim() : "",
    pct,
    habits: habits.map(({ ratio, ...habit }) => habit),
  };
}

export function parseBoard(md) {
  const week = md.match(/^Week: *(\S+)/m)?.[1];
  if (!week) return null;
  const read = md.match(/^Read: *(.*)$/m)?.[1].trim() ?? "";
  return { week, read, sides: ["Merl", "Sara"].map((name) => parseSide(md, name)) };
}

export function boardIsCurrent(board, today) {
  return !!board && board.week === mondayOf(today);
}

export function boardHeadline(board, today) {
  if (!board) return "No score here yet";
  if (!boardIsCurrent(board, today)) return "New week, no score here yet";
  const [merl, sara] = board.sides.map((s) => s.pct);
  if (merl === null && sara === null) return "No score here yet";
  if (sara === null) return "Waiting on Sara";
  if (merl === null) return "Waiting on Merl";
  if (merl === 0 && sara === 0) return "Fresh week, nobody's moved";
  if (merl === sara) return `Dead even at ${merl}%`;
  return sara > merl ? `Sara's up by ${sara - merl}` : `Merl's up by ${merl - sara}`;
}

const monthDay = new Intl.DateTimeFormat("en-US", { timeZone: "UTC", month: "short", day: "numeric" });

export function readLabel(board, today) {
  const m = board?.read.match(/^(\d{4}-\d{2}-\d{2}) (\d{2}):(\d{2})$/);
  if (!m || !parseDate(m[1])) return "";
  const [, day, hour, minute] = m;
  const time = `${hour % 12 || 12}:${minute} ${hour < 12 ? "AM" : "PM"}`;
  return day === today ? `as of ${time}` : `as of ${monthDay.format(new Date(day))}, ${time}`;
}

// What moves this side's score, best pay for one more first. Every habit is
// worth the same share of the score, so one more of a small target pays most.
export function nextMoves(side) {
  const share = 100 / side.habits.length;
  return side.habits
    .filter((h) => h.done < h.target)
    .map(({ name, unit, done, target }) => {
      const left = target - done;
      const points = (n) => (share * n) / target;
      return { name, unit, left, each: points(Math.min(1, left)), all: points(left) };
    })
    .sort((a, b) => b.each - a.each);
}
