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
      { name: "Sam Ortiz (Studio)", summary: "confirm the next session, 1 day." },
      { name: "Taylor Reyes", summary: "follow up on the proposal, 4 days." },
    ],
  });
});

test("distinguishes an empty brief from a missing or unrecognizable brief", () => {
  assert.deepEqual(parseDailyBrief("Date: 2026-11-26\n## Today\nNo picks.\n"), {
    date: "2026-11-26",
    picks: [],
  });
  assert.equal(parseDailyBrief("Date: 2026-11-26\n## Questions\n"), null);
  assert.equal(parseDailyBrief("## Today\n"), null);
});

test("the brief date rolls over at midnight in Phoenix", () => {
  assert.equal(briefDateToday(new Date("2026-11-27T06:59:59Z")), "2026-11-26");
  assert.equal(briefDateToday(new Date("2026-11-27T07:00:00Z")), "2026-11-27");
});
