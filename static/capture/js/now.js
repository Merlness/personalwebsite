// The clock picks. One ladder, no model: given the day's facts and the time,
// it returns the moves in order. The first one is the only thing Today shows.
//
// The Discord bot runs the same ladder for its "now" command
// (internal/claudia/now.go). Keep the two in step.
//
//   1. a task due today or inside 48 hours
//   2. the workout, once the clock passes 11:00 (the bot's workout ask)
//   3. the next person of the five
//   4. the workout, before 11:00
//   5. the day's money move
//   6. a task that went overdue in the last 14 days
//   7. Friday's one parked item to look at again
// An empty ladder means nothing is owed.

export const WORKOUT_FIRST_AT = 11 * 60;
export const DEADLINE_DAYS = 2;
export const OVERDUE_DAYS = 14;
export const WEEK_CAP = 4;

const PRI = { High: 0, Medium: 1, Low: 2 };

function addDays(iso, n) {
  return new Date(Date.parse(iso) + n * 86400000).toISOString().slice(0, 10);
}

// The lead phrase of a task line: its first **bold** span, else the text.
export function taskTitle(text) {
  const m = text.match(/\*\*(.+?)\*\*/);
  return (m ? m[1] : text).replace(/\*\*/g, "").replace(/\s+/g, " ").trim();
}

// A short stable key, so "Not now" survives a repaint.
export function taskKey(task) {
  let h = 2166136261;
  for (const ch of taskTitle(task.text)) h = Math.imul(h ^ ch.codePointAt(0), 16777619) >>> 0;
  return "t" + h.toString(16).padStart(8, "0");
}

export function ladder({ today, minutes, openPeople = [], tasks = [], workout = null, money = null, parkedCheck = null, skipped = [] }) {
  const skip = new Set(skipped);
  const dated = tasks.map((t, i) => ({ t, i })).filter(({ t }) => t.due && !t.done);
  const soon = addDays(today, DEADLINE_DAYS);
  const floor = addDays(today, -OVERDUE_DAYS);

  const deadlines = dated
    .filter(({ t }) => t.due >= today && t.due <= soon)
    .sort((a, b) => (a.t.due < b.t.due ? -1 : a.t.due > b.t.due ? 1 : PRI[a.t.priority] - PRI[b.t.priority] || a.i - b.i))
    .map(({ t }) => ({ kind: "deadline", key: taskKey(t), task: t }));
  const overdue = dated
    .filter(({ t }) => t.due < today && t.due >= floor)
    .sort((a, b) => PRI[a.t.priority] - PRI[b.t.priority] || (a.t.due > b.t.due ? -1 : a.t.due < b.t.due ? 1 : a.i - b.i))
    .map(({ t }) => ({ kind: "overdue", key: taskKey(t), task: t }));

  const train = workout && workout.name && !workout.loggedToday && workout.week < WEEK_CAP
    ? [{ kind: "workout", key: "workout", workout }]
    : [];
  const people = openPeople.map((pick) => ({ kind: "person", key: "p:" + pick.name.toLowerCase(), pick }));
  const cash = money && money.action && !money.loggedToday ? [{ kind: "money", key: "money", action: money.action }] : [];
  const parked = parkedCheck && parkedCheck.task ? [{ kind: "parked", key: "parked-check", ...parkedCheck }] : [];

  const afterEleven = minutes >= WORKOUT_FIRST_AT;
  return [
    ...deadlines,
    ...(afterEleven ? train : []),
    ...people,
    ...(afterEleven ? [] : train),
    ...cash,
    ...overdue,
    ...parked,
  ].filter((m) => !skip.has(m.key));
}

// "After this: 3 people, training, 1 task." Empty when nothing follows.
export function afterLine(moves) {
  const rest = moves.slice(1);
  if (!rest.length) return "";
  const n = (kind) => rest.filter((m) => m.kind === kind).length;
  const parts = [];
  const tasks = n("deadline") + n("overdue");
  if (n("person")) parts.push(n("person") === 1 ? "1 person" : `${n("person")} people`);
  if (n("workout")) parts.push("training");
  if (n("money")) parts.push("the money move");
  if (tasks) parts.push(tasks === 1 ? "1 task" : `${tasks} tasks`);
  if (n("parked")) parts.push("1 parked item to check");
  return `After this: ${parts.join(", ")}.`;
}
