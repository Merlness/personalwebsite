import { test } from "node:test";
import assert from "node:assert/strict";
import { parseThreads, reachList } from "../js/threads.js";

const MD = [
  "# Threads",
  "",
  "**Refreshed** long prose with | pipes | that is not a table.",
  "",
  "## I owe",
  "",
  "| Person | Org | Email | What I owe | Last message | Days silent | Draft exists | Next action | Source |",
  "|---|---|---|---|---|---|---|---|---|",
  "| Tessa Aldridge | Juniper Women's Center | `t@x.org` | Pick a Jan morning for a tour | 2026-12-03 | 1 | yes, 12-04 |  | thread `1a0000000000a002` |",
  "| Kirsten Colby | K Colby Consulting | `k@x.com` | Pick a new time | 2026-10-22 | 43 | no |  | thread `1a0000000000a004` (original ask); `1a0000000000a005` |",
  "| Sunridge contact | Sunridge | none | Call back | n/a | 74 or 75 | no |  | phone |",
  "",
  "## They owe me",
  "",
  "| Person | Org | Email | What they owe | Last message | Days silent | Draft exists | Next action | Source |",
  "|---|---|---|---|---|---|---|---|---|",
  "| Lionel Dane | TC/Foxglove | `l@x.com` | A reply to great meeting you | 2026-12-02 | 2 | no |  | thread `1a2400aa00bb00cc` |",
  "",
  "## Written off",
  "",
  "| Person | Org | Email | What I owe | Last message | Days silent | Draft exists | Next action | Source |",
  "|---|---|---|---|---|---|---|---|---|",
  "| Old Person | X | y | z | 2026-08-01 | 90 | no |  | thread `1a0000000000aaaa` |",
].join("\n");

test("parseThreads reads the I owe and They owe me tables only", () => {
  const t = parseThreads(MD);
  assert.equal(t.owe.length, 3);
  assert.equal(t.owed.length, 1);
  assert.deepEqual(t.owe[0], {
    name: "Tessa Aldridge",
    org: "Juniper Women's Center",
    what: "Pick a Jan morning for a tour",
    days: 1,
    draft: true,
    low: false,
    link: "https://mail.google.com/mail/?authuser=merl@bennusystems.com#all/1a0000000000a002",
  });
  assert.equal(t.owe[1].link.endsWith("#all/1a0000000000a004"), true, "the first thread id wins");
  assert.equal(t.owe[2].link, null);
  assert.equal(t.owe[2].days, 74);
  assert.equal(t.owed[0].what, "A reply to great meeting you");
});

test("reachList drops today's five and puts the freshest first", () => {
  const t = parseThreads(MD);
  assert.deepEqual(reachList(t.owe, ["tessa aldridge"]).map((x) => x.name), ["Kirsten Colby", "Sunridge contact"]);
  assert.deepEqual(parseThreads("").owe, []);
  const mixed = parseThreads(MD.replace("Pick a new time", "Nothing explicit; a forward, low signal")).owe;
  assert.deepEqual(reachList(mixed).map((x) => x.name), ["Tessa Aldridge", "Sunridge contact", "Kirsten Colby"], "low signal goes last");
});
