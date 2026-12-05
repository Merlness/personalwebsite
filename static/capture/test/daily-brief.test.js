import test from "node:test";
import assert from "node:assert/strict";
import { briefDateToday, parseDailyBrief } from "../js/daily-brief.js";

test("reads only the numbered follow-ups in the morning brief", () => {
  const brief = [
    "# Daily Brief",
    "",
    "Date: 2026-11-26 (Thursday. Written by the cloud morning run.)",
    "",
    "## Today",
    "",
    "1. **Sam Ortiz (Studio)** — confirm the next session, 1 day.",
    "2. **Taylor Reyes** — follow up on the proposal, 4 days.",
    "Events to sign up for: 2.",
    "",
    "## Questions",
    "1. **This belongs elsewhere** — needs review.",
  ].join("\r\n");
  assert.deepEqual(parseDailyBrief(brief), {
    date: "2026-11-26",
    picks: [
      { name: "Sam Ortiz (Studio)", summary: "confirm the next session, 1 day.", link: null },
      { name: "Taylor Reyes", summary: "follow up on the proposal, 4 days.", link: null },
    ],
    workout: "",
    money: "",
    parkedCheck: null,
  });
});

test("distinguishes an empty brief from a missing or unrecognizable brief", () => {
  assert.deepEqual(parseDailyBrief("Date: 2026-11-26\n## Today\nNo picks.\n"), {
    date: "2026-11-26",
    picks: [],
    workout: "",
    money: "",
    parkedCheck: null,
  });
  assert.equal(parseDailyBrief("Date: 2026-11-26\n## Questions\n"), null);
  assert.equal(parseDailyBrief("## Today\n"), null);
});

test("the brief date rolls over at midnight in Phoenix", () => {
  assert.equal(briefDateToday(new Date("2026-11-27T06:59:59Z")), "2026-11-26");
  assert.equal(briefDateToday(new Date("2026-11-27T07:00:00Z")), "2026-11-27");
});

test("reads the Gmail link at the end of a pick and the workout and money lines", () => {
  const brief = [
    "Date: 2026-12-05 (Saturday.)",
    "",
    "## Today",
    "",
    "1. **Tammy Abernethy** — pick a Jan morning for a tour, 1 day. [Gmail](https://mail.google.com/mail/?authuser=merl@bennusystems.com#all/1a234630ab6c85e0)",
    "2. **Logan** — draft accurate, 17 days. [link](https://evil.example/x)",
    "",
    "## Workout",
    "",
    "Day 1, Absolute Force, 45 minutes. Week: 0 of 3 done.",
    "",
    "## Money",
    "Send the Ethos invoice.",
    "",
    "## Questions",
  ].join("\n");
  const b = parseDailyBrief(brief);
  assert.deepEqual(b.picks[0], {
    name: "Tammy Abernethy",
    summary: "pick a Jan morning for a tour, 1 day.",
    link: "https://mail.google.com/mail/?authuser=merl@bennusystems.com#all/1a234630ab6c85e0",
  });
  assert.equal(b.picks[1].link, null, "only Gmail links are kept");
  assert.equal(b.picks[1].summary, "draft accurate, 17 days.");
  assert.equal(b.workout, "Day 1, Absolute Force, 45 minutes. Week: 0 of 3 done.");
  assert.equal(b.money, "Send the Ethos invoice.");
});

test("reads Friday's one parked item to check, and nothing when the section is missing", () => {
  const md = "Date: 2026-12-11\n\n## Today\n\n1. **A B** — why.\n\n## Parked check\n\n**Old lead.** — He replied on Thursday.\n\n## Questions\n";
  assert.deepEqual(parseDailyBrief(md).parkedCheck, { title: "Old lead.", why: "He replied on Thursday." });
  assert.equal(parseDailyBrief("Date: 2026-12-11\n\n## Today\n\n1. **A B** — why.\n").parkedCheck, null);
  assert.equal(parseDailyBrief("Date: 2026-12-11\n\n## Today\n\n## Parked check\n\nNone this week.\n").parkedCheck, null);
});
