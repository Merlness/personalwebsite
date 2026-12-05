import { test } from "node:test";
import assert from "node:assert/strict";
import { phoenixStamp, parseContacted, contactFor, appendContact } from "../js/contacted.js";

const FILE = "# Contacted\n\n## Log\n\n- 2026-12-04 09:10 | Tammy Abernethy | sent, tapped Sent in Discord\n- 2026-12-04 | Logan | skipped, waiting on his reply\n- 2026-12-03 10:00 | Taylor Wellman | texted\n";

test("phoenixStamp is Phoenix local time", () => {
  assert.equal(phoenixStamp(new Date("2026-12-05T00:30:00Z")), "2026-12-04 17:30");
});

test("parseContacted reads one day and marks skips", () => {
  const got = parseContacted(FILE, "2026-12-04");
  assert.deepEqual(got.map((c) => [c.name, c.skipped]), [["Tammy Abernethy", false], ["Logan", true]]);
  assert.equal(contactFor(FILE, "2026-12-04", "tammy  abernethy").time, "09:10");
  assert.equal(contactFor(FILE, "2026-12-04", "Taylor Wellman"), null);
});

test("appendContact writes one line per person per day", () => {
  const now = new Date("2026-12-04T18:00:00Z"); // 11:00 Phoenix
  const once = appendContact(FILE, { name: "Taylor Wellman", how: "sent, tapped Sent in the app", now });
  assert.ok(once.endsWith("- 2026-12-04 11:00 | Taylor Wellman | sent, tapped Sent in the app\n"));
  assert.equal(appendContact(once, { name: "Taylor Wellman", how: "again", now }), once);
  assert.equal(appendContact(FILE, { name: "Tammy Abernethy", how: "again", now }), FILE);
  assert.match(appendContact("", { name: "A | B\nC", how: "x", now }), /\| A B C \| x/);
});
