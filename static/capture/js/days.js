// Days as "YYYY-MM-DD" strings. The math is in UTC, so no time zone can shift
// a day.

const DAY_MS = 86400000;

const isoDay = (ms) => new Date(ms).toISOString().slice(0, 10);

// The round trip catches a day that does not exist, like 2026-02-30.
export function parseDate(text) {
  const ms = /^\d{4}-\d{2}-\d{2}$/.test(text || "") ? Date.parse(text) : NaN;
  return !Number.isNaN(ms) && isoDay(ms) === text ? text : null;
}

export const addDays = (day, n) => isoDay(Date.parse(day) + n * DAY_MS);
export const daysBetween = (from, to) => Math.round((Date.parse(to) - Date.parse(from)) / DAY_MS);
export const dayCount = (n) => `${n} ${n === 1 ? "day" : "days"}`;
