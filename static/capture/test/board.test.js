import { test } from "node:test";
import assert from "node:assert/strict";
import { parseBoard, boardHeadline, boardIsCurrent, readLabel, nextMoves } from "../js/board.js";

const TODAY = "2026-12-29";

const habit = (done, target, name = "Habit") => `- ${name} | Done: ${done} | Target: ${target}`;
const zeros = (n) => Array.from({ length: n }, () => habit(0, 5));

function file({ merl = [], sara = [], says = "", week = "2026-12-28", read = "2026-12-29 16:45" } = {}) {
  return [
    "---", "tags: [goals-board, pulse, private]", "aliases: [Goals board snapshot]", "created: 2026-12-29", "---", "",
    "# Goals board snapshot", "",
    "Written by `tools/board_snapshot.py` for the Casa app. A copy, not the board: do not edit it by hand.", "",
    `Week: ${week}`, `Read: ${read}`, "",
    "## Merl", "", ...merl, "",
    "## Sara", "", ...(says ? [`Says: ${says}`, ""] : []), ...sara, "",
  ].join("\n");
}

const MERL_22 = [habit(117, 150, "Cardio points"), habit(15, 15, "People reached"), ...zeros(6)];
const SARA_23 = [habit(1, 4), habit(1, 1), habit(60, 150), habit(1, 5), ...zeros(4)];
const headline = (parts, today = TODAY) => boardHeadline(parseBoard(file(parts)), today);

test("parseBoard reads the week, the read time, both sides and their habits", () => {
  const md = file({
    merl: [habit(15, 15, "People reached")],
    sara: ["- Charter application time | Done: 1 | Target: 4 | Unit: hr"],
    says: "Merl only 11%???...shameful.",
  });
  assert.deepEqual(parseBoard(md), {
    week: "2026-12-28",
    read: "2026-12-29 16:45",
    sides: [
      { name: "Merl", says: "", pct: 100, habits: [{ name: "People reached", done: 15, target: 15, unit: "", pct: 100 }] },
      { name: "Sara", says: "Merl only 11%???...shameful.", pct: 25, habits: [{ name: "Charter application time", done: 1, target: 4, unit: "hr", pct: 25 }] },
    ],
  });
});

test("parseBoard gives null for empty text or text with no week", () => {
  assert.equal(parseBoard(""), null);
  assert.equal(parseBoard("# Goals board snapshot\n\n## Merl\n\n- Walks | Done: 1 | Target: 2\n"), null);
});

test("a missing side still shows, Merl first, with no habits and no score", () => {
  const b = parseBoard("Week: 2026-12-28\n\n## Sara\n\n- Walks | Done: 1 | Target: 2\n");
  assert.deepEqual(b.sides[0], { name: "Merl", says: "", pct: null, habits: [] });
  assert.equal(b.sides[1].name, "Sara");
});

test("going over a target never pays more than 100", () => {
  const [merl] = parseBoard(file({ merl: [habit(30, 10), habit(0, 10)] })).sides;
  assert.equal(merl.habits[0].pct, 100);
  assert.equal(merl.pct, 50);
});

test("a target below 1 or missing counts as 1", () => {
  const [merl] = parseBoard(file({ merl: [habit(1, 0.5), habit(1, 0), "- Walks | Done: 1"] })).sides;
  assert.deepEqual(merl.habits.map((h) => h.pct), [100, 100, 100]);
});

test("a side's score averages the unrounded habits", () => {
  const [merl] = parseBoard(file({ merl: [habit(1, 8), habit(0, 1)] })).sides;
  assert.equal(merl.habits[0].pct, 13);
  assert.equal(merl.pct, 6);
});

test("the live board's week scores 22 to 23 and Sara is up by 1", () => {
  const b = parseBoard(file({ merl: MERL_22, sara: SARA_23 }));
  assert.deepEqual(b.sides.map((s) => s.pct), [22, 23]);
  assert.equal(boardHeadline(b, TODAY), "Sara's up by 1");
});

test("the headline says who leads, a tie, or a week nobody has started", () => {
  assert.equal(headline({ merl: [habit(62, 100)], sara: [habit(50, 100)] }), "Merl's up by 12");
  assert.equal(headline({ merl: [habit(23, 100)], sara: [habit(23, 100)] }), "Dead even at 23%");
  assert.equal(headline({ merl: zeros(1), sara: zeros(1) }), "Fresh week, nobody's moved");
});

test("the headline says which side is still missing", () => {
  assert.equal(headline({ merl: zeros(1) }), "Waiting on Sara");
  assert.equal(headline({ sara: zeros(1) }), "Waiting on Merl");
  assert.equal(headline({}), "No score here yet");
});

test("the headline gives no score for no board or an old week", () => {
  assert.equal(boardHeadline(null, TODAY), "No score here yet");
  assert.equal(headline({ merl: MERL_22, sara: SARA_23 }, "2027-01-04"), "New week, no score here yet");
});

test("a board is current from its Monday through its Sunday", () => {
  const b = parseBoard(file());
  assert.equal(boardIsCurrent(b, "2026-12-28"), true);
  assert.equal(boardIsCurrent(b, "2027-01-03"), true);
  assert.equal(boardIsCurrent(b, "2026-12-27"), false);
  assert.equal(boardIsCurrent(b, "2027-01-04"), false);
  assert.equal(boardIsCurrent(null, TODAY), false);
});

test("readLabel gives the time today and adds the date on another day", () => {
  const b = parseBoard(file());
  assert.equal(readLabel(b, TODAY), "as of 4:45 PM");
  assert.equal(readLabel(parseBoard(file({ read: "2026-12-28 16:45" })), TODAY), "as of Dec 28, 4:45 PM");
});

test("readLabel writes midnight and noon as 12", () => {
  const at = (time) => readLabel(parseBoard(file({ read: `${TODAY} ${time}` })), TODAY);
  assert.equal(at("00:05"), "as of 12:05 AM");
  assert.equal(at("12:05"), "as of 12:05 PM");
});

test("readLabel is empty when the read time is missing or malformed", () => {
  assert.equal(readLabel(parseBoard("Week: 2026-12-28\n"), TODAY), "");
  assert.equal(readLabel(parseBoard(file({ read: "yesterday" })), TODAY), "");
});

test("readLabel is empty for a date that cannot exist", () => {
  assert.equal(readLabel(parseBoard(file({ read: "2026-13-45 10:00" })), TODAY), "");
});

test("a missing or garbled Done counts as 0", () => {
  const [merl] = parseBoard(file({ merl: ["- Walks | Target: 5", habit("lots", 5), habit(5, 5)] })).sides;
  assert.deepEqual(merl.habits.map((h) => [h.done, h.pct]), [[0, 0], [0, 0], [5, 100]]);
  assert.equal(merl.pct, 33);
});

const moves = (merl) => nextMoves(parseBoard(file({ merl })).sides[0]);

test("nextMoves puts the habit that pays most for one more first", () => {
  const got = moves([habit(1, 12, "Meals"), habit(0, 2, "Strength"), habit(0, 1, "Offers"), habit(117, 150, "Cardio")]);
  assert.deepEqual(got.map((m) => m.name), ["Offers", "Strength", "Meals", "Cardio"]);
});

test("nextMoves leaves out a habit that is full or over", () => {
  assert.deepEqual(moves([habit(17, 15, "People"), habit(1, 1, "Posts")]), []);
});

test("nextMoves gives what is left, the points for one more, and for all of it", () => {
  const [m] = moves([habit(0, 2, "Strength"), ...Array.from({ length: 7 }, () => habit(5, 5))]);
  assert.deepEqual(m, { name: "Strength", unit: "", left: 2, each: 6.25, all: 12.5 });
});

test("one more never pays more than what is left", () => {
  const [m] = moves([habit(3.5, 4, "Hours")]);
  assert.deepEqual([m.left, m.each, m.all], [0.5, 12.5, 12.5]);
});

test("nextMoves is empty for a side with no habits", () => {
  assert.deepEqual(moves([]), []);
});
