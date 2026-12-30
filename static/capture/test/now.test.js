import { test } from "node:test";
import assert from "node:assert/strict";
import { ladder, afterLine, taskTitle, taskKey } from "../js/now.js";

const TODAY = "2026-12-05";
const task = (priority, due, text) => ({ priority, due, text, done: false });
const person = (name) => ({ name, summary: "why" });
const workout = { name: "Day 1, Absolute Force", loggedToday: false, week: 0 };
const kinds = (moves) => moves.map((m) => m.kind);

test("a task due inside 48 hours comes first, before people and training", () => {
  const moves = ladder({
    today: TODAY, minutes: 9 * 60,
    openPeople: [person("Tessa Aldridge")],
    tasks: [task("Low", "2026-12-07", "**Watch for the invite.**"), task("High", "2026-12-07", "**Cornershop grant.** more"), task("Medium", "2026-12-15", "Later")],
    workout,
  });
  assert.deepEqual(kinds(moves), ["deadline", "deadline", "person", "workout"]);
  assert.equal(taskTitle(moves[0].task.text), "Cornershop grant.", "same due date: High before Low");
});

test("the workout sits after people before 11:00 and before them from 11:00", () => {
  const base = { today: TODAY, openPeople: [person("A B"), person("C D")], workout };
  assert.deepEqual(kinds(ladder({ ...base, minutes: 10 * 60 + 59 })), ["person", "person", "workout"]);
  assert.deepEqual(kinds(ladder({ ...base, minutes: 11 * 60 })), ["workout", "person", "person"]);
});

test("no workout move once it is logged, or once the week holds four", () => {
  const base = { today: TODAY, minutes: 12 * 60 };
  assert.deepEqual(kinds(ladder({ ...base, workout: { ...workout, loggedToday: true } })), []);
  assert.deepEqual(kinds(ladder({ ...base, workout: { ...workout, week: 4 } })), []);
  assert.deepEqual(kinds(ladder({ ...base, workout: { ...workout, name: null } })), []);
});

test("money, then recent overdue tasks, then the parked check; older overdue never shows", () => {
  const moves = ladder({
    today: TODAY, minutes: 17 * 60,
    tasks: [
      task("Low", "2026-12-03", "Two days late, low"),
      task("High", "2026-11-25", "Ten days late, high"),
      task("High", "2026-11-20", "Fifteen days late"),
      task("High", null, "No date"),
    ],
    money: { action: "Send the Atlas invoice.", loggedToday: false },
    parkedCheck: { title: "Old lead", why: "He replied.", task: {} },
  });
  assert.deepEqual(kinds(moves), ["money", "overdue", "overdue", "parked"]);
  assert.equal(moves[1].task.text, "Ten days late, high", "priority first");
  assert.equal(moves[2].task.text, "Two days late, low");
});

test("money leaves the ladder once something is logged today", () => {
  assert.deepEqual(kinds(ladder({ today: TODAY, minutes: 600, money: { action: "x", loggedToday: true } })), []);
  assert.deepEqual(kinds(ladder({ today: TODAY, minutes: 600, money: { action: "", loggedToday: false } })), []);
});

test("Not now removes that one move and nothing else", () => {
  const tasks = [task("High", "2026-12-06", "**First.**"), task("High", "2026-12-07", "**Second.**")];
  const all = ladder({ today: TODAY, minutes: 720, tasks, workout });
  const without = ladder({ today: TODAY, minutes: 720, tasks, workout, skipped: [all[0].key, "workout"] });
  assert.deepEqual(without.map((m) => taskTitle(m.task.text)), ["Second."]);
});

test("an empty ladder means nothing is owed", () => {
  assert.deepEqual(ladder({ today: TODAY, minutes: 720 }), []);
});

test("task keys are stable and differ between tasks", () => {
  const a = task("High", null, "**Cornershop grant.** updated notes change");
  const b = task("High", null, "**Cornershop grant.** other notes");
  assert.equal(taskKey(a), taskKey(b), "the key follows the title, not the notes");
  assert.notEqual(taskKey(a), taskKey(task("High", null, "**Other.**")));
  assert.match(taskKey(a), /^t[0-9a-f]{8}$/);
});

test("afterLine counts what follows the first move", () => {
  const moves = ladder({
    today: TODAY, minutes: 9 * 60,
    openPeople: [person("A B"), person("C D"), person("E F")],
    tasks: [task("High", "2026-12-06", "Due"), task("Low", "2026-12-01", "Late")],
    workout, money: { action: "Invoice", loggedToday: false },
  });
  assert.equal(afterLine(moves), "After this: 3 people, training, the money move, 1 task.");
  assert.equal(afterLine(moves.slice(0, 1)), "");
  assert.equal(afterLine([moves[0], moves[1]]), "After this: 1 person.");
});
