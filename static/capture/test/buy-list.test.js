import { test } from "node:test";
import assert from "node:assert/strict";
import {
  PRIORITIES,
  parseBuyList,
  addItem,
  updateItem,
  buyItem,
  unbuyItem,
  deleteItem,
} from "../js/buy-list.js";
import { costOf } from "../js/pipe-line.js";

const PURIFIER = "- [ ] Water purifier | Price: $40 | Note: for the kitchen | Added: 2026-12-28 | Source: Casa app";
const CHARGER = "- [ ] Phone charger | Added: 2026-12-20 | Source: Keep";
const BOOTS = "- [ ] Black boots | Price: $120 | Size: 11 | Note: for the gala | Added: 2026-12-27 | Source: Casa app";
const SUIT = "- [ ] Suit | Price: $400 | Added: 2026-12-26";
const LAMP = "- [x] Desk lamp | Price: $25 | Added: 2026-11-01 | List: Now | Bought: 2026-12-10";
const CABLE = "- [X] HDMI cable";

const FILE = `---
tags: [shopping]
created: 2026-09-01
---

# Shopping

Things that are not in the food plan. The morning run adds some of these.

- Costco closes at 6 on Sunday

<!--
- [ ] Example item | Price: $10 | Added: 2026-01-01
-->

## Now

${PURIFIER}
${CHARGER}

## Soon

${BOOTS}

## Eventually

${SUIT}

## Bought

${LAMP}
${CABLE}
`;

// Whole expected files. The function form keeps "$" literal.
const without = (md, line) => md.replace(`${line}\n`, "");
const onTopOf = (md, heading, line) => md.replace(`## ${heading}\n\n`, () => `## ${heading}\n\n${line}\n`);

const names = (items) => items.map((i) => i.name);

const STALE = { message: "That item changed. Refresh and try again." };

// ---------- parseBuyList ----------

test("PRIORITIES run from most to least urgent", () => {
  assert.deepEqual(PRIORITIES, ["Now", "Soon", "Eventually"]);
});

test("parseBuyList reads every field of an open item", () => {
  assert.deepEqual(parseBuyList(FILE).Now[0], {
    line: PURIFIER,
    name: "Water purifier",
    price: 40,
    note: "for the kitchen",
    added: "2026-12-28",
    bought: null,
    priority: "Now",
  });
});

test("parseBuyList leaves missing fields empty", () => {
  assert.deepEqual(parseBuyList("## Eventually\n\n- [ ] Suit\n").Eventually, [
    { line: "- [ ] Suit", name: "Suit", price: null, note: "", added: null, bought: null, priority: "Eventually" },
  ]);
});

test("parseBuyList files items by heading, and skips comments and plain bullets", () => {
  const list = parseBuyList(FILE);
  assert.deepEqual(names(list.Now), ["Water purifier", "Phone charger"]);
  assert.deepEqual(names(list.Soon), ["Black boots"]);
  assert.deepEqual(names(list.Eventually), ["Suit"]);
  assert.deepEqual(names(list.bought), ["Desk lamp", "HDMI cable"]);
});

test("parseBuyList shows an open item in Soon when it is filed anywhere else", () => {
  const md = "# Shopping\n\n- [ ] Before any list\n\n## Household\n\n- [ ] Under another heading\n\n## Bought\n\n- [ ] Unchecked by hand\n";
  const list = parseBuyList(md);
  assert.deepEqual(names(list.Soon), ["Before any list", "Under another heading", "Unchecked by hand"]);
  assert.deepEqual(list.Soon.map((i) => i.priority), ["Soon", "Soon", "Soon"]);
  assert.deepEqual(list.bought, []);
});

test("parseBuyList counts a checked item as bought under any heading", () => {
  const list = parseBuyList("## Now\n\n- [x] Socks\n- [ ] Belt\n\n## Household\n\n- [X] Broom\n");
  assert.deepEqual(names(list.bought), ["Socks", "Broom"]);
  assert.deepEqual(names(list.Now), ["Belt"]);
  assert.deepEqual(names(list.Soon), []);
});

test("parseBuyList sorts bought items newest first, undated last", () => {
  const md = "## Bought\n\n- [x] No date\n- [x] December | Bought: 2026-12-30\n- [x] January | Bought: 2027-01-02\n- [x] November | Bought: 2026-11-15\n";
  assert.deepEqual(names(parseBuyList(md).bought), ["January", "December", "November", "No date"]);
});

test("parseBuyList takes the priority of a bought item from List, else Soon", () => {
  const md = "## Bought\n\n- [x] A | List: Eventually\n- [x] B | List: Household\n- [x] C\n";
  assert.deepEqual(parseBuyList(md).bought.map((i) => i.priority), ["Eventually", "Soon", "Soon"]);
});

// ---------- addItem ----------

test("addItem puts the new line on top of its list and changes nothing else", () => {
  const out = addItem(FILE, { name: "Yoga mat", priority: "Now", price: 19.5, note: "thick one" }, "2026-12-29");
  assert.equal(
    out,
    onTopOf(FILE, "Now", "- [ ] Yoga mat | Price: $19.50 | Note: thick one | Added: 2026-12-29 | Source: Casa app")
  );
});

test("addItem leaves out an empty price and note", () => {
  const out = addItem(FILE, { name: "Yoga mat", priority: "Eventually", price: null, note: "" }, "2026-12-29");
  assert.equal(parseBuyList(out).Eventually[0].line, "- [ ] Yoga mat | Added: 2026-12-29 | Source: Casa app");
});

test("addItem fills an empty list with one blank line on each side", () => {
  const out = addItem("## Now\n\n## Soon\n\n- [ ] Belt\n", { name: "Socks", priority: "Now", price: null, note: "" }, "2026-12-29");
  assert.equal(out, "## Now\n\n- [ ] Socks | Added: 2026-12-29 | Source: Casa app\n\n## Soon\n\n- [ ] Belt\n");
});

test("addItem creates a missing heading before Bought", () => {
  const md = "# Shopping\n\n## Now\n\n- [ ] Belt\n\n## Bought\n\n- [x] Socks\n";
  const out = addItem(md, { name: "Suit", priority: "Eventually", price: 400, note: "" }, "2026-12-29");
  assert.equal(
    out,
    "# Shopping\n\n## Now\n\n- [ ] Belt\n\n## Eventually\n\n- [ ] Suit | Price: $400 | Added: 2026-12-29 | Source: Casa app\n\n## Bought\n\n- [x] Socks\n"
  );
});

test("addItem creates a missing heading at the end when there is no Bought", () => {
  const md = "# Shopping\n\n## Now\n\n- [ ] Belt\n";
  const out = addItem(md, { name: "Suit", priority: "Soon", price: null, note: "" }, "2026-12-29");
  assert.equal(out, "# Shopping\n\n## Now\n\n- [ ] Belt\n\n## Soon\n\n- [ ] Suit | Added: 2026-12-29 | Source: Casa app\n");
});

test("addItem files an unknown priority under Soon", () => {
  const out = addItem(FILE, { name: "Yoga mat", priority: "Someday", price: null, note: "" }, "2026-12-29");
  assert.deepEqual(names(parseBuyList(out).Soon), ["Yoga mat", "Black boots"]);
});

test("addItem turns pipes and newlines the user typed into spaces", () => {
  const out = addItem(FILE, { name: " USB hub | 4 port\nblack ", priority: "Now", price: null, note: "desk |\n\n office" }, "2026-12-29");
  assert.equal(
    parseBuyList(out).Now[0].line,
    "- [ ] USB hub 4 port black | Note: desk office | Added: 2026-12-29 | Source: Casa app"
  );
});

test("addItem writes a typed price in one format", () => {
  const priceField = (price) => {
    const out = addItem(FILE, { name: "Desk", priority: "Now", price, note: "" }, "2026-12-29");
    return parseBuyList(out).Now[0].line.split(" | ")[1];
  };
  assert.equal(priceField("about $40"), "Price: $40");
  assert.equal(priceField("5.49"), "Price: $5.49");
  assert.equal(priceField("no idea"), "Added: 2026-12-29", "text with no number is no price");
});

test("addItem refuses an empty name", () => {
  const fields = { priority: "Now", price: 5, note: "" };
  assert.throws(() => addItem(FILE, { ...fields, name: "" }, "2026-12-29"), { message: "Give it a name" });
  assert.throws(() => addItem(FILE, { ...fields, name: " \n " }, "2026-12-29"), { message: "Give it a name" });
});

// ---------- updateItem ----------

test("updateItem edits the line where it is when the priority is the same", () => {
  const out = updateItem(FILE, BOOTS, { name: "Black leather boots", priority: "Soon", price: 135, note: "for the wedding" });
  assert.equal(
    out,
    FILE.replace(BOOTS, () => "- [ ] Black leather boots | Price: $135 | Size: 11 | Note: for the wedding | Added: 2026-12-27 | Source: Casa app")
  );
});

test("updateItem keeps the position of an item that is not first in its list", () => {
  const out = updateItem(FILE, CHARGER, { name: "USB-C charger", priority: "Now", price: null, note: "" });
  assert.deepEqual(names(parseBuyList(out).Now), ["Water purifier", "USB-C charger"]);
});

test("updateItem moves the line to the top of the new list when the priority changes", () => {
  const out = updateItem(FILE, CHARGER, { name: "Phone charger", priority: "Eventually", price: null, note: "" });
  assert.equal(out, onTopOf(without(FILE, CHARGER), "Eventually", CHARGER));
});

test("updateItem creates the heading when the new list does not exist yet", () => {
  const md = "## Now\n\n- [ ] Belt\n- [ ] Suit\n\n## Bought\n\n- [x] Socks\n";
  const out = updateItem(md, "- [ ] Suit", { name: "Suit", priority: "Eventually", price: null, note: "" });
  assert.equal(out, "## Now\n\n- [ ] Belt\n\n## Eventually\n\n- [ ] Suit\n\n## Bought\n\n- [x] Socks\n");
});

test("updateItem removes a price and a note that the user cleared", () => {
  const out = updateItem(FILE, PURIFIER, { name: "Water purifier", priority: "Now", price: null, note: "" });
  assert.equal(out, FILE.replace(PURIFIER, "- [ ] Water purifier | Added: 2026-12-28 | Source: Casa app"));
});

test("updateItem leaves an item under its odd heading when it stays in Soon", () => {
  const md = "## Soon\n\n- [ ] Belt\n\n## Household\n\n- [ ] Broom | Note: old\n";
  const out = updateItem(md, "- [ ] Broom | Note: old", { name: "Broom", priority: "Soon", price: null, note: "wide" });
  assert.equal(out, "## Soon\n\n- [ ] Belt\n\n## Household\n\n- [ ] Broom | Note: wide\n");
});

test("updateItem refuses an empty name", () => {
  assert.throws(
    () => updateItem(FILE, SUIT, { name: "  ", priority: "Eventually", price: 400, note: "" }),
    { message: "Give it a name" }
  );
});

// ---------- buyItem and unbuyItem ----------

test("buyItem checks the item and moves it to the top of Bought", () => {
  const bought = "- [x] Water purifier | Price: $40 | Note: for the kitchen | Added: 2026-12-28 | Source: Casa app | List: Now | Bought: 2026-12-30";
  assert.equal(buyItem(FILE, PURIFIER, "2026-12-30"), onTopOf(without(FILE, PURIFIER), "Bought", bought));
});

test("buyItem creates Bought at the end when it is missing", () => {
  const out = buyItem("## Now\n\n- [ ] Socks\n- [ ] Belt\n", "- [ ] Socks", "2026-12-30");
  assert.equal(out, "## Now\n\n- [ ] Belt\n\n## Bought\n\n- [x] Socks | List: Now | Bought: 2026-12-30\n");
});

test("buyItem records Soon for an item under an odd heading", () => {
  const out = buyItem("## Household\n\n- [ ] Broom\n- [ ] Mop\n\n## Bought\n", "- [ ] Broom", "2026-12-30");
  assert.equal(parseBuyList(out).bought[0].line, "- [x] Broom | List: Soon | Bought: 2026-12-30");
});

test("unbuyItem undoes buyItem exactly for the top item of a list", () => {
  const bought = buyItem(FILE, PURIFIER, "2026-12-30");
  assert.equal(unbuyItem(bought, parseBuyList(bought).bought[0].line), FILE);
});

test("an item that is bought and then unbought returns to the list it came from", () => {
  for (const [priority, line] of [["Now", CHARGER], ["Soon", BOOTS], ["Eventually", SUIT]]) {
    const bought = buyItem(FILE, line, "2026-12-30");
    const back = parseBuyList(unbuyItem(bought, parseBuyList(bought).bought[0].line));
    assert.equal(back[priority][0].line, line);
    assert.deepEqual(names(back.bought), ["Desk lamp", "HDMI cable"]);
  }
});

test("unbuyItem sends an item with no List to Soon", () => {
  assert.equal(unbuyItem(FILE, CABLE), onTopOf(without(FILE, CABLE), "Soon", "- [ ] HDMI cable"));
});

// ---------- deleteItem and stale lines ----------

test("deleteItem takes out the one line and nothing else", () => {
  assert.equal(deleteItem(FILE, CHARGER), without(FILE, CHARGER));
});

test("deleteItem leaves the same text in a comment alone", () => {
  const md = "<!--\n- [ ] Socks\n-->\n\n## Now\n\n- [ ] Socks\n- [ ] Belt\n";
  assert.equal(deleteItem(md, "- [ ] Socks"), "<!--\n- [ ] Socks\n-->\n\n## Now\n\n- [ ] Belt\n");
});

test("every change to a line that is gone throws", () => {
  const gone = "- [ ] Toaster | Added: 2026-12-01";
  assert.throws(() => updateItem(FILE, gone, { name: "Toaster", priority: "Now", price: null, note: "" }), STALE);
  assert.throws(() => buyItem(FILE, gone, "2026-12-30"), STALE);
  assert.throws(() => unbuyItem(FILE, "- [x] Toaster | List: Now | Bought: 2026-12-01"), STALE);
  assert.throws(() => deleteItem(FILE, gone), STALE);
});

// ---------- costOf ----------

test("costOf adds the known prices in whole cents and counts the rest", () => {
  const items = [{ price: 1.1 }, { price: 2.2 }, { price: null }]; // 1.1 + 2.2 is 3.3000000000000003 in floats
  assert.deepEqual(costOf(items), { cost: 3.3, unpriced: 1 });
});
