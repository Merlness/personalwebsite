import { test } from "node:test";
import assert from "node:assert/strict";
import { parseScore, parseMoney, moneyLine, appendMoney, weekScore, mondayOf } from "../js/score.js";

const SCORE = "# Score\n\n- 2026-11-29 | people 5/5 sent, 0 skipped | workout full | money yes | lines yes | normal\n- 2026-11-30 | people 3/5 sent, 1 skipped | workout no answer | money no | lines no | normal\n- 2026-12-01 | people 2/5 sent, 0 skipped | workout full | money yes | lines no | hard week\n";
const MONEY = "# Money Log\n\n- 2026-11-28 10:00 | payment $900 | old month\n- 2026-12-01 09:00 | invoice $2,000 | Atlas\n- 2026-12-02 16:20 | payment $1,850.50 | Atlas paid\n- 2026-12-03 16:20 | Called Kellan about the bid\n";

test("parseScore reads the bot's daily lines", () => {
  const s = parseScore(SCORE);
  assert.equal(s.length, 3);
  assert.deepEqual(s[1], { day: "2026-11-30", sent: 3, total: 5, skipped: 1, workout: "no answer", money: "no" });
});

test("parseMoney sorts kinds and reads dollars", () => {
  const m = parseMoney(MONEY);
  assert.deepEqual(m.map((x) => [x.kind, x.amount]), [["payment", 900], ["invoice", 2000], ["payment", 1850.5], ["note", 0]]);
});

test("moneyLine and appendMoney", () => {
  const line = moneyLine({ kind: "payment", amount: "$2,000", note: "Atlas | training", now: new Date("2026-12-04T23:04:00Z") });
  assert.equal(line, "- 2026-12-04 16:04 | payment $2,000 | Atlas training");
  assert.equal(moneyLine({ kind: "proposal", amount: "", note: "", now: new Date("2026-12-04T23:04:00Z") }), "- 2026-12-04 16:04 | proposal");
  const fresh = appendMoney("", line);
  assert.match(fresh, /^---\ntags: \[money-log, pulse\]\ncreated: 2026-12-04\n---/);
  assert.ok(fresh.endsWith(line + "\n"));
});

test("weekScore adds closed days, today's contacts, ledger sessions, and month payments", () => {
  assert.equal(mondayOf("2026-12-03"), "2026-11-30");
  const w = weekScore({
    scoreMd: SCORE,
    contactedMd: "- 2026-12-03 09:00 | A | sent\n- 2026-12-03 09:05 | B | skipped\n",
    ledgerMd: "## 2026-12-01 | Day 1: Absolute Force\n",
    moneyMd: MONEY,
    today: "2026-12-03",
  });
  assert.equal(w.peopleToday, 1);
  assert.equal(w.peopleWeek, 3 + 2 + 1);
  assert.equal(w.workoutsWeek, 1);
  assert.equal(w.moneyMonth, 1850.5);
  assert.equal(w.moneyActions.length, 3);
});
