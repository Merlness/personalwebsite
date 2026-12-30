import { test } from "node:test";
import assert from "node:assert/strict";
import { draftLink, parseDrafts } from "../js/drafts.js";

test("draftLink opens the exact draft, or the thread without a draft id", () => {
  // 0x1a1a6c2d3e4f5a6b = 1880934735955319403
  assert.equal(
    draftLink("1a1a6c2d3e4f5a6b", "r-1000000000000000007"),
    "https://mail.google.com/mail/?authuser=merl@bennusystems.com#all?compose=thread-f:" + BigInt("0x1a1a6c2d3e4f5a6b").toString() + "%2Bmsg-a:r-1000000000000000007",
  );
  assert.equal(draftLink("1a1a6c2d3e4f5a6b", null), "https://mail.google.com/mail/?authuser=merl@bennusystems.com#all/1a1a6c2d3e4f5a6b");
  assert.equal(draftLink("not-hex", "r-123456"), null);
});

const MD = `---
tags: [drafts, pulse]
---
# Today's drafts

Date: 2026-12-05

## Tessa Aldridge
Draft: r-1000000000000000007 | Thread: 1a0000000000a002 | To: tessa@example.org
Subject: Re: Great meeting you

Hi Tessa,

Tuesday or Wednesday morning in January works. Which one is better for you?

Merl Martin
Founder & CEO, Bennu Systems

## Lowell
Draft: r-2222222 | Thread: 1a1111111111aaaa | To: lowell@example.com
Subject: Quick follow-up

Hi Lowell, short one.
`;

test("parseDrafts reads each pick's draft words exactly", () => {
  const d = parseDrafts(MD);
  assert.equal(d.date, "2026-12-05");
  const t = d.byName["tessa aldridge"];
  assert.equal(t.subject, "Re: Great meeting you");
  assert.equal(t.to, "tessa@example.org");
  assert.equal(t.body, "Hi Tessa,\n\nTuesday or Wednesday morning in January works. Which one is better for you?\n\nMerl Martin\nFounder & CEO, Bennu Systems");
  assert.match(t.link, /compose=thread-f:\d+%2Bmsg-a:r-1000000000000000007$/);
  assert.equal(d.byName.lowell.body, "Hi Lowell, short one.");
  assert.deepEqual(parseDrafts("").byName, {});
});
