// pulse/food-staples.md: the food Merl buys again and again. Each line says how
// long the item lasts and when it was last bought, and that is enough to work
// out the next trip. Also reads the meals in pulse/food-plan.md, which this app
// never writes.

import {
  parseLine, withFields, withName, oneLine, needName,
  bulletsUnder, replaceLine, removeLine, insertAfter, insertUnder,
  toCents, formatPrice, parsePrice, costOf,
} from "./pipe-line.js";
import { parseDate, addDays, daysBetween, dayCount } from "./days.js";

const SECTION = "Staples";
const ANY_STORE = "Any store";
// One trip also covers what runs out in the two days after it.
const LOOK_AHEAD = 2;
const STILL_HAVE_DAYS = 3;

function toStaple(line) {
  const { heads: [name], fields } = parseLine(line);
  const every = parseInt(fields.every, 10);
  return {
    line,
    name,
    use: fields.for || "",
    every: every > 0 ? every : 7,
    price: parsePrice(fields.price),
    store: fields.store || ANY_STORE,
    note: fields.note || "",
    from: parseDate(fields.from),
    bought: parseDate(fields.bought),
    hold: parseDate(fields.hold),
  };
}

export function parseStaples(md) {
  return bulletsUnder(md, SECTION).map(({ line }) => toStaple(line)).filter((s) => s.name);
}

export function dueDate(staple, today) {
  const { from, bought, every, hold } = staple;
  return [from, bought && addDays(bought, every), hold].filter(Boolean).sort().at(-1) || today;
}

export function staplePlan(staples, today) {
  const items = staples
    .map((s) => {
      const due = dueDate(s, today);
      return { ...s, due, days: daysBetween(today, due) };
    })
    .sort((a, b) => a.days - b.days);
  const boughtToday = items.filter((i) => i.bought === today);
  const rest = items.filter((i) => i.bought !== today);
  const next = rest.filter((i) => i.days <= LOOK_AHEAD);
  const soon = rest.filter((i) => i.days > LOOK_AHEAD && i.days <= 7);
  const home = rest.filter((i) => i.days > 7);

  const byStore = new Map();
  for (const i of next) byStore.set(i.store, [...(byStore.get(i.store) || []), i]);
  const stores = [...byStore]
    .map(([store, list]) => ({ store, items: list, ...costOf(list) }))
    .sort((a, b) => (a.store === ANY_STORE) - (b.store === ANY_STORE));

  const weekly = toCents(staples.reduce((sum, s) => sum + ((s.price || 0) * 7) / s.every, 0));
  return { next, soon, home, boughtToday, stores, ...costOf(next), weekly };
}

export function markBought(md, line, today) {
  const { from, every } = toStaple(line);
  // Food bought early is not used before From, so it lasts from that day on.
  const hold = from > today ? addDays(from, every) : "";
  return replaceLine(md, line, withFields(line, { Bought: today, Hold: hold }), SECTION);
}

// The plan lists an item LOOK_AHEAD days early, so the hold runs that much longer.
export function stillHave(md, line, today) {
  return replaceLine(md, line, withFields(line, { Hold: addDays(today, STILL_HAVE_DAYS + LOOK_AHEAD) }), SECTION);
}

export function restoreStaple(md, line, previousLine) {
  return replaceLine(md, line, previousLine, SECTION);
}

export function saveStaple(md, line, { name, every, price, store, use }) {
  const cleanName = needName(name);
  const days = Number(every);
  if (!Number.isInteger(days) || days < 1) throw new Error("How many days does it last?");
  const saved = withFields(line === null ? `- ${cleanName}` : withName(line, cleanName), {
    For: oneLine(use),
    Every: dayCount(days),
    Price: formatPrice(price),
    Store: oneLine(store),
  });
  if (line !== null) return replaceLine(md, line, saved, SECTION);
  const last = bulletsUnder(md, SECTION).at(-1);
  return last ? insertAfter(md, last.at, saved) : insertUnder(md, SECTION, saved);
}

export function removeStaple(md, line) {
  return removeLine(md, line, SECTION);
}

export function parseMeals(md) {
  return bulletsUnder(md, "Meals").map(({ line }) => {
    const { heads: [slot, name], fields } = parseLine(line, 2);
    return {
      slot,
      name,
      what: fields.what || "",
      time: fields.time || "",
      from: parseDate(fields.from),
      until: parseDate(fields.until),
      how: (fields.how || "").split(";").map((step) => step.trim()).filter(Boolean),
    };
  }).filter((m) => m.name);
}

export function mealsOn(meals, today) {
  return {
    now: meals.filter((m) => (!m.from || m.from <= today) && (!m.until || m.until >= today)),
    coming: meals.filter((m) => m.from > today).sort((a, b) => daysBetween(b.from, a.from)),
  };
}
