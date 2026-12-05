import { test } from "node:test";
import assert from "node:assert/strict";
import { parseWorkoutPlan, parseExercise, dayLabel, buildLedgerEntry, upsertLedgerEntry, weekSessions, loggedOn } from "../js/workout-log.js";

const CARD = `WORKOUT

Day: Day 2 - Deceleration and Structure

PLAN

Warm-up, 6-8 min:

- Elliptical, 4 min
- Glute bridge, 1 x 12

Block A, posterior chain:

- A1. DB Romanian deadlift, 4 x 6, 3-second lowering, rest 90s. Start 40-45 lb DBs.
- A2. Cable row, 4 x 8, rest 75s

Finisher:

- Stability ball leg curl, 3 x 10-12

ADJUSTMENT

- 100% = planned session
- 80% = reduce one accessory set

ACTUALS

Readiness:

Notes:
`;

test("parseWorkoutPlan lists exercises between PLAN and ADJUSTMENT, grouped", () => {
  const { items } = parseWorkoutPlan(CARD);
  assert.deepEqual(items.map((i) => i.group), ["Warm-up, 6-8 min:", "Warm-up, 6-8 min:", "Block A, posterior chain:", "Block A, posterior chain:", "Finisher:"]);
  assert.equal(items[2].text, "A1. DB Romanian deadlift, 4 x 6, 3-second lowering, rest 90s. Start 40-45 lb DBs.");
  assert.ok(!items.some((i) => i.text.includes("100%")), "adjustment bullets excluded");
});

test("parseWorkoutPlan handles a card with no exercises", () => {
  assert.deepEqual(parseWorkoutPlan("WORKOUT\n\nno plan today").items, []);
});

test("current coach cards show the exercise blocks and keep substitutions out of the checklist", () => {
  const card = [
    "WORKOUT", "", "Day: Day 1, Absolute Force.", "",
    "WARM-UP, 6 min", "- Bike, 4 min", "",
    "BLOCK A, lower push and upper push", "- A1. DB split squat", "- A2. Chest press", "",
    "FINISHER", "- Suitcase carry", "",
    "SWAP, if the hip is loud", "- Low step-ups", "",
    "HOME PLAN, no equipment", "- Push-ups", "",
    "ADJUSTMENT", "- Skip the carry if short on time.", "",
    "ACTUALS", "Notes:",
  ].join("\r\n");
  const { introduction, items, options } = parseWorkoutPlan(card);
  assert.match(introduction, /Day 1/);
  assert.doesNotMatch(introduction, /WARM-UP/);
  assert.deepEqual(items.map(({ group, text }) => [group, text]), [
    ["WARM-UP, 6 min", "Bike, 4 min"],
    ["BLOCK A, lower push and upper push", "A1. DB split squat"],
    ["BLOCK A, lower push and upper push", "A2. Chest press"],
    ["FINISHER", "Suitcase carry"],
  ]);
  assert.match(options, /HOME PLAN/);
  assert.match(options, /Low step-ups/);
  assert.doesNotMatch(options, /ACTUALS/);
});

test("parseExercise splits a card line into name, scheme, load, and description", () => {
  assert.deepEqual(
    parseExercise("A1. DB Bulgarian split squat, 3 x 8 to 12 each leg, 25 lb DBs, rest 60 to 90 seconds. Climb toward a clean 12."),
    { name: "DB Bulgarian split squat", scheme: "3 x 8 to 12 each leg", load: "25 lb DBs", description: "rest 60 to 90 seconds. Climb toward a clean 12." },
  );
  assert.deepEqual(parseExercise("Bike, easy to brisk, 4 min"), { name: "Bike", scheme: "4 min", load: "", description: "easy to brisk." });
  assert.deepEqual(parseExercise("Band pull-apart, 1 x 15"), { name: "Band pull-apart", scheme: "1 x 15", load: "", description: "" });
});

test("dayLabel turns the active-day line into the ledger heading", () => {
  assert.equal(dayLabel("Day 1, Absolute Force (week of 11/30, session 1)"), "Day 1: Absolute Force");
  assert.equal(dayLabel("Day 2: Deceleration And Structure"), "Day 2: Deceleration And Structure");
  assert.equal(dayLabel(null), "Workout");
});

const ROWS = [
  { name: "Bike", scheme: "4 min", load: "", done: true },
  { name: "Chest press machine", scheme: "3 x 10 to 12", load: "130 lb", done: true },
  { name: "Suitcase carry", scheme: "2 x 45 seconds", load: "25 lb", done: false },
];

test("buildLedgerEntry writes the ledger's own table format", () => {
  const entry = buildLedgerEntry({ date: "2026-12-05", label: "Day 1: Absolute Force", started: "17:05", finished: "17:52", minutes: 47, rows: ROWS, notes: "Hip fine.\nPress felt heavy." });
  assert.equal(entry, [
    "## 2026-12-05 | Day 1: Absolute Force",
    "",
    "Source: phone app. Started 17:05, finished 17:52 (47 minutes).",
    "",
    "| Exercise | Sets x Reps | Load | RPE | Notes |",
    "|---|---:|---|---:|---|",
    "| Bike | 4 min |  |  |  |",
    "| Chest press machine | 3 x 10 to 12 | 130 lb |  |  |",
    "",
    "Skipped: Suitcase carry.",
    "",
    "Session notes: Hip fine. Press felt heavy.",
    "",
  ].join("\n"));
});

const LEDGER = "# Workout Ledger\n\n## Entries\n\n## 2026-12-01 | Day 2: Deceleration\n\nDone.\n";

test("upsertLedgerEntry appends, replaces a bot tap entry, and never doubles", () => {
  const entry = buildLedgerEntry({ date: "2026-12-05", label: "Day 1: Absolute Force", rows: ROWS });
  const appended = upsertLedgerEntry(LEDGER, entry, "2026-12-05");
  assert.ok(appended.endsWith(entry));
  assert.equal(upsertLedgerEntry(appended, entry, "2026-12-05"), appended, "a second Done writes nothing");

  const tapped = LEDGER + "\n## 2026-12-05 | Day 1: Absolute Force\n\nSource: Discord tap at 17:52. Full session.\n";
  const replaced = upsertLedgerEntry(tapped, entry, "2026-12-05");
  assert.doesNotMatch(replaced, /Discord tap/);
  assert.equal(replaced.match(/## 2026-12-05/g).length, 1);

  const sport = LEDGER + "\n## 2026-12-05 | Volleyball\n\nDuration: 60 minutes\n";
  const both = upsertLedgerEntry(sport, entry, "2026-12-05");
  assert.match(both, /Volleyball/);
  assert.match(both, /Day 1: Absolute Force/);
});

test("weekSessions counts program days from Monday and ignores sports", () => {
  const md = [
    "## 2026-11-30 | Day 1: Absolute Force", // Monday
    "## 2026-11-29 | Day 4: Armor", // last week
    "## 2026-12-02 | Volleyball",
    "## 2026-12-03 | Day 2: Deceleration",
    "## 2026-12-03 | Day 5: Mobility", // same date counts once
  ].join("\n");
  assert.equal(weekSessions(md, "2026-12-04"), 2);
  assert.equal(loggedOn(md, "2026-12-03"), true);
  assert.equal(loggedOn(md, "2026-12-02"), false);
});
