import { test } from "node:test";
import assert from "node:assert/strict";
import {
  parseStaples,
  dueDate,
  staplePlan,
  markBought,
  stillHave,
  restoreStaple,
  saveStaple,
  removeStaple,
  parseMeals,
  mealsOn,
} from "../js/food.js";

const YOGURT = "- Plain nonfat Greek yogurt, 32 oz | For: Breakfast | Every: 5 days | Price: $5.49 | Store: Any store | From: 2026-12-28 | Bought: 2026-12-29 | Hold: 2027-01-05";
const OATS = "- Rolled oats, 42 oz | For: Breakfast | Every: 30 days | Price: $4 | Brand: Quaker | Store: Costco | From: 2026-12-28";
const BANANAS = "- Bananas | Every: 4 days | Note: green ones last longer";
const PANTRY_NOTE = "- Pantry shelf | Price: $9";

const FILE = `---
tags: [food, shopping]
created: 2026-12-28
---

# Food staples

Prices come from the last receipt. Edit them freely.

## Staples

<!--
Format:
- Example item | For: Dinner | Every: 7 days | Price: $1 | Store: Costco
-->

### Breakfast

${YOGURT}
${OATS}

### Snacks

${BANANAS}

## Notes

${PANTRY_NOTE}
`;

// The whole file with one line changed. The function form keeps "$" literal.
const fileWith = (oldLine, newLine) => FILE.replace(oldLine, () => newLine);

// A parsed staple with only the fields that a test cares about.
const staple = (fields) => ({
  line: `- ${fields.name || "Eggs"}`,
  name: "Eggs", use: "", every: 7, price: null, store: "Any store", note: "",
  from: null, bought: null, hold: null,
  ...fields,
});

const names = (items) => items.map((i) => i.name);

const STALE = { message: "That item changed. Refresh and try again." };

// ---------- parseStaples ----------

test("parseStaples reads every field of a staple", () => {
  assert.deepEqual(parseStaples(FILE)[0], {
    line: YOGURT,
    name: "Plain nonfat Greek yogurt, 32 oz",
    use: "Breakfast",
    every: 5,
    price: 5.49,
    store: "Any store",
    note: "",
    from: "2026-12-28",
    bought: "2026-12-29",
    hold: "2027-01-05",
  });
});

test("parseStaples fills in defaults when a line is only a name", () => {
  assert.deepEqual(parseStaples("## Staples\n\n- Bananas\n"), [{
    line: "- Bananas",
    name: "Bananas",
    use: "",
    every: 7,
    price: null,
    store: "Any store",
    note: "",
    from: null,
    bought: null,
    hold: null,
  }]);
});

test("parseStaples reads across subheadings, and skips comments and other sections", () => {
  assert.deepEqual(names(parseStaples(FILE)), ["Plain nonfat Greek yogurt, 32 oz", "Rolled oats, 42 oz", "Bananas"]);
});

test("parseStaples takes the heading and the keys in any case and any order", () => {
  const [rice] = parseStaples("## staples\n\n- Rice | note: water ratio 1:2 | STORE: Costco | every: 10 days | for: Dinner\n");
  assert.equal(rice.note, "water ratio 1:2", "only the first colon splits");
  assert.equal(rice.store, "Costco");
  assert.equal(rice.every, 10);
  assert.equal(rice.use, "Dinner");
});

test("parseStaples falls back to 7 days when Every is not a positive number", () => {
  const md = "## Staples\n\n- A | Every: often\n- B | Every: 0 days\n- C | Every: -2 days\n- D | Every:\n";
  assert.deepEqual(parseStaples(md).map((s) => s.every), [7, 7, 7, 7]);
});

test("parseStaples reads a price however a person writes it", () => {
  const priceOf = (text) => parseStaples(`## Staples\n\n- Eggs | Price: ${text}\n`)[0].price;
  assert.equal(priceOf("$5.49"), 5.49);
  assert.equal(priceOf("5.49"), 5.49);
  assert.equal(priceOf("~$40"), 40);
  assert.equal(priceOf("about $40"), 40);
  assert.equal(priceOf("$1,200"), 1200);
  assert.equal(priceOf("not sure yet"), null);
});

test("parseStaples treats a malformed date as no date", () => {
  const [eggs] = parseStaples("## Staples\n\n- Eggs | From: next week | Bought: 2026-13-45 | Hold: 1/5/2027\n");
  assert.equal(eggs.from, null);
  assert.equal(eggs.bought, null);
  assert.equal(eggs.hold, null);
});

// ---------- dueDate ----------

test("dueDate is the latest of From, Bought plus Every, and Hold", () => {
  const today = "2026-12-28";
  const eggs = staple({ every: 5, from: "2026-12-10", bought: "2026-12-20", hold: "2026-12-22" });
  assert.equal(dueDate(eggs, today), "2026-12-25", "the last purchase runs out after the hold");
  assert.equal(dueDate({ ...eggs, hold: "2026-12-30" }, today), "2026-12-30", "a later hold wins");
  assert.equal(dueDate({ ...eggs, from: "2027-01-04" }, today), "2027-01-04", "a later start wins");
});

test("dueDate is today when a staple has no dates", () => {
  assert.equal(dueDate(staple({}), "2026-12-28"), "2026-12-28");
});

test("dueDate counts across month ends, leap days, and year ends", () => {
  const today = "2026-12-28";
  assert.equal(dueDate(staple({ bought: "2027-01-29", every: 5 }), today), "2027-02-03");
  assert.equal(dueDate(staple({ bought: "2028-02-27", every: 3 }), today), "2028-03-01");
  assert.equal(dueDate(staple({ bought: "2026-12-29", every: 5 }), today), "2027-01-03");
});

// ---------- staplePlan ----------

test("staplePlan puts 2 days or less in next, 3 to 7 in soon, and the rest in home", () => {
  const plan = staplePlan([
    staple({ name: "Today", from: "2026-12-30" }),
    staple({ name: "In 2", from: "2027-01-01" }),
    staple({ name: "In 3", from: "2027-01-02" }),
    staple({ name: "In 7", from: "2027-01-06" }),
    staple({ name: "In 8", from: "2027-01-07" }),
  ], "2026-12-30");
  assert.deepEqual(names(plan.next), ["Today", "In 2"]);
  assert.deepEqual(names(plan.soon), ["In 3", "In 7"]);
  assert.deepEqual(names(plan.home), ["In 8"]);
});

test("staplePlan lists a late item first, with its due date and negative days", () => {
  const milk = staple({ name: "Milk", from: "2026-12-28" });
  const eggs = staple({ name: "Eggs", bought: "2026-12-20", every: 5 });
  const plan = staplePlan([milk, eggs], "2026-12-28");
  assert.deepEqual(plan.next, [
    { ...eggs, due: "2026-12-25", days: -3 },
    { ...milk, due: "2026-12-28", days: 0 },
  ]);
});

test("staplePlan keeps file order for items due on the same day", () => {
  const plan = staplePlan([
    staple({ name: "Zucchini", from: "2026-12-29" }),
    staple({ name: "Apples", from: "2026-12-29" }),
    staple({ name: "Milk", from: "2026-12-28" }),
  ], "2026-12-28");
  assert.deepEqual(names(plan.next), ["Milk", "Zucchini", "Apples"]);
});

test("staplePlan lists items bought today by due date, and in no other list", () => {
  const plan = staplePlan([
    staple({ name: "Rice", bought: "2026-12-28", every: 30 }),
    staple({ name: "Yogurt", bought: "2026-12-28", every: 5 }),
    staple({ name: "Fresh bread", bought: "2026-12-28", every: 1 }),
    staple({ name: "Eggs", bought: "2026-12-27", every: 5 }),
    staple({ name: "Milk", from: "2026-12-28" }),
  ], "2026-12-28");
  assert.deepEqual(
    plan.boughtToday.map((i) => [i.name, i.due, i.days]),
    [["Fresh bread", "2026-12-29", 1], ["Yogurt", "2027-01-02", 5], ["Rice", "2027-01-27", 30]]
  );
  assert.deepEqual(names(plan.next), ["Milk"]);
  assert.deepEqual(names(plan.soon), ["Eggs"], "bought yesterday is not bought today");
  assert.deepEqual(names(plan.home), []);
});

test("staplePlan leaves items bought today out of the trip cost, but not out of the weekly cost", () => {
  const plan = staplePlan([
    staple({ name: "Fresh bread", bought: "2026-12-28", every: 1, price: 2 }), // 14 a week
    staple({ name: "Fruit", bought: "2026-12-28", every: 1 }),
    staple({ name: "Milk", from: "2026-12-28", price: 4 }), // 4 a week
  ], "2026-12-28");
  assert.equal(plan.cost, 4);
  assert.equal(plan.unpriced, 0);
  assert.deepEqual(plan.stores.map((s) => names(s.items)), [["Milk"]]);
  assert.equal(plan.weekly, 18);
});

test("staplePlan groups the next trip by store, with Any store last", () => {
  const plan = staplePlan([
    staple({ name: "Bananas", store: "Any store", price: 1.5 }),
    staple({ name: "Oats", store: "Costco", price: 4 }),
    staple({ name: "Mango", store: "Trader Joe's", price: 3 }),
    staple({ name: "Nuts", store: "Costco" }),
    staple({ name: "Later", store: "Sprouts", price: 8, from: "2027-01-02" }),
  ], "2026-12-28");
  assert.deepEqual(
    plan.stores.map((s) => ({ ...s, items: names(s.items) })),
    [
      { store: "Costco", items: ["Oats", "Nuts"], cost: 4, unpriced: 1 },
      { store: "Trader Joe's", items: ["Mango"], cost: 3, unpriced: 0 },
      { store: "Any store", items: ["Bananas"], cost: 1.5, unpriced: 0 },
    ]
  );
});

test("staplePlan costs the next trip in whole cents and counts unpriced items", () => {
  const plan = staplePlan([
    staple({ name: "Eggs", price: 1.1 }),
    staple({ name: "Milk", price: 2.2 }), // 1.1 + 2.2 is 3.3000000000000003 in floats
    staple({ name: "Fruit" }),
    staple({ name: "Later", price: 50, from: "2027-01-20" }),
  ], "2026-12-28");
  assert.equal(plan.cost, 3.3);
  assert.equal(plan.unpriced, 1);
});

test("staplePlan averages the full plan per week, also for staples that have not started", () => {
  const plan = staplePlan([
    staple({ name: "Yogurt", price: 5.49, every: 5 }), // 7.686 a week
    staple({ name: "Oats", price: 10, every: 14, from: "2027-03-01" }), // 5 a week
    staple({ name: "Fruit", every: 3 }),
  ], "2026-12-28");
  assert.equal(plan.weekly, 12.69);
});

// ---------- marking, holding, undo ----------

test("markBought sets Bought in place, removes Hold, and changes nothing else", () => {
  assert.equal(
    markBought(FILE, YOGURT, "2027-01-05"),
    fileWith(YOGURT, "- Plain nonfat Greek yogurt, 32 oz | For: Breakfast | Every: 5 days | Price: $5.49 | Store: Any store | From: 2026-12-28 | Bought: 2027-01-05")
  );
});

test("markBought adds Bought at the end the first time", () => {
  assert.equal(markBought(FILE, OATS, "2026-12-30"), fileWith(OATS, `${OATS} | Bought: 2026-12-30`));
});

test("markBought leaves the same text in a comment or another section alone", () => {
  const eggs = "- Eggs | Every: 7 days";
  const md = `## Ideas\n\n${eggs}\n\n## Staples\n\n<!--\n${eggs}\n-->\n\n${eggs}\n\n## Notes\n\n${eggs}\n`;
  assert.equal(
    markBought(md, eggs, "2026-12-28"),
    `## Ideas\n\n${eggs}\n\n## Staples\n\n<!--\n${eggs}\n-->\n\n${eggs} | Bought: 2026-12-28\n\n## Notes\n\n${eggs}\n`
  );
});

test("markBought holds food bought before its From date until From plus Every", () => {
  const md = "## Staples\n\n- Eggs | Every: 7 days | From: 2027-01-03 | Note: brown\n- Milk\n";
  assert.equal(
    markBought(md, "- Eggs | Every: 7 days | From: 2027-01-03 | Note: brown", "2026-12-28"),
    "## Staples\n\n- Eggs | Every: 7 days | From: 2027-01-03 | Note: brown | Bought: 2026-12-28 | Hold: 2027-01-10\n- Milk\n"
  );
});

test("markBought replaces an earlier Hold in place when From is after today", () => {
  const md = "## Staples\n\n- Eggs | Every: 7 days | Hold: 2026-12-30 | From: 2027-01-03\n";
  assert.equal(
    markBought(md, "- Eggs | Every: 7 days | Hold: 2026-12-30 | From: 2027-01-03", "2026-12-28"),
    "## Staples\n\n- Eggs | Every: 7 days | Hold: 2027-01-10 | From: 2027-01-03 | Bought: 2026-12-28\n"
  );
});

test("markBought counts 7 days from a coming From date when the line has no Every", () => {
  const out = markBought("## Staples\n\n- Eggs | From: 2027-01-03\n", "- Eggs | From: 2027-01-03", "2026-12-28");
  assert.equal(parseStaples(out)[0].hold, "2027-01-10");
});

test("markBought removes Hold when From is today", () => {
  const md = "## Staples\n\n- Eggs | Every: 7 days | From: 2026-12-28 | Hold: 2027-01-02\n";
  assert.equal(
    markBought(md, "- Eggs | Every: 7 days | From: 2026-12-28 | Hold: 2027-01-02", "2026-12-28"),
    "## Staples\n\n- Eggs | Every: 7 days | From: 2026-12-28 | Bought: 2026-12-28\n"
  );
});

test("food bought before its From date is not asked for again until that food runs out", () => {
  const md = "## Staples\n\n- Eggs | Every: 7 days | From: 2027-01-03\n";
  const staples = parseStaples(markBought(md, "- Eggs | Every: 7 days | From: 2027-01-03", "2026-12-28"));
  const nextOn = (day) => names(staplePlan(staples, day).next);
  assert.deepEqual(nextOn("2027-01-02"), []);
  assert.deepEqual(nextOn("2027-01-07"), []);
  assert.deepEqual(nextOn("2027-01-08"), ["Eggs"], "2 days before it runs out on 2027-01-10");
});

test("stillHave adds a Hold date and changes nothing else", () => {
  // 3 days off the list, plus the 2 days that the plan looks ahead.
  assert.equal(stillHave(FILE, OATS, "2026-12-30"), fileWith(OATS, `${OATS} | Hold: 2027-01-04`));
});

test("stillHave replaces an earlier Hold in place", () => {
  assert.equal(
    stillHave(FILE, YOGURT, "2027-01-05"),
    fileWith(YOGURT, YOGURT.replace("Hold: 2027-01-05", "Hold: 2027-01-10"))
  );
});

test("stillHave keeps an item off the next list for exactly 3 days", () => {
  const late = "- Eggs | Every: 7 days | Bought: 2026-12-20";
  const dueInTwoDays = "- Milk | From: 2027-01-01";
  const md = `## Staples\n\n${late}\n${dueInTwoDays}\n`;
  const today = "2026-12-30";
  assert.deepEqual(names(staplePlan(parseStaples(md), today).next), ["Eggs", "Milk"], "both are on the list before the tap");

  const held = parseStaples(stillHave(stillHave(md, late, today), dueInTwoDays, today));

  const nextOn = (day) => names(staplePlan(held, day).next);
  assert.deepEqual(nextOn("2026-12-30"), [], "today");
  assert.deepEqual(nextOn("2026-12-31"), [], "tomorrow");
  assert.deepEqual(nextOn("2027-01-01"), [], "the day after");
  assert.deepEqual(nextOn("2027-01-02"), ["Eggs", "Milk"], "day 3");
});

test("restoreStaple undoes a purchase exactly", () => {
  const bought = markBought(FILE, YOGURT, "2027-01-05");
  const boughtLine = parseStaples(bought)[0].line;
  assert.equal(restoreStaple(bought, boughtLine, YOGURT), FILE);
});

// ---------- saveStaple ----------

test("saveStaple rewrites the edited fields in place and keeps the others", () => {
  const out = saveStaple(FILE, OATS, { name: "Steel cut oats", every: 21, price: 6.5, store: "Trader Joe's", use: "Snack" });
  assert.equal(
    out,
    fileWith(OATS, "- Steel cut oats | For: Snack | Every: 21 days | Price: $6.50 | Brand: Quaker | Store: Trader Joe's | From: 2026-12-28")
  );
});

test("saveStaple removes the Price field when the price is cleared", () => {
  const fields = { name: "Rolled oats, 42 oz", every: 30, store: "Costco", use: "Breakfast" };
  const expected = fileWith(OATS, "- Rolled oats, 42 oz | For: Breakfast | Every: 30 days | Brand: Quaker | Store: Costco | From: 2026-12-28");
  assert.equal(saveStaple(FILE, OATS, { ...fields, price: null }), expected);
  assert.equal(saveStaple(FILE, OATS, { ...fields, price: "" }), expected);
});

test("saveStaple adds a new staple after the last one in the section", () => {
  const out = saveStaple(FILE, null, { name: "Almonds", every: 14, price: 12, store: "Costco", use: "Snack" });
  const added = parseStaples(out).at(-1);
  assert.deepEqual(
    [added.name, added.use, added.every, added.price, added.store],
    ["Almonds", "Snack", 14, 12, "Costco"]
  );
  assert.equal(out, fileWith(BANANAS, `${BANANAS}\n${added.line}`));
});

test("saveStaple creates the Staples section at the end when it is missing", () => {
  const md = "# Food staples\n\nNothing here yet.\n";
  const out = saveStaple(md, null, { name: "Eggs", every: 7, price: "$3.99", store: "Any store", use: "Breakfast" });
  assert.ok(out.startsWith(`${md}\n## Staples\n`), "the old text is untouched and the heading follows it");
  assert.deepEqual(parseStaples(out).map((s) => [s.name, s.price]), [["Eggs", 3.99]]);
});

test("saveStaple turns pipes and newlines the user typed into spaces", () => {
  const out = saveStaple(FILE, BANANAS, { name: " Bananas |  ripe\nones ", every: 4, price: null, store: "Fry's | Mesa", use: "Snack\n| Breakfast" });
  const saved = parseStaples(out)[2];
  assert.equal(saved.name, "Bananas ripe ones");
  assert.equal(saved.store, "Fry's Mesa");
  assert.equal(saved.use, "Snack Breakfast");
  assert.equal(saved.note, "green ones last longer");
});

test("saveStaple refuses an empty name", () => {
  const fields = { every: 7, price: null, store: "Any store", use: "" };
  assert.throws(() => saveStaple(FILE, null, { ...fields, name: "" }), { message: "Give it a name" });
  assert.throws(() => saveStaple(FILE, OATS, { ...fields, name: "  \n " }), { message: "Give it a name" });
});

test("saveStaple refuses an Every that is not a whole number of days", () => {
  for (const every of [0, -1, 2.5, null, "", "often"]) {
    assert.throws(
      () => saveStaple(FILE, OATS, { name: "Oats", every, price: null, store: "Costco", use: "" }),
      { message: "How many days does it last?" },
      `every: ${JSON.stringify(every)}`
    );
  }
});

// ---------- removing and stale lines ----------

test("removeStaple takes out the one line and nothing else", () => {
  assert.equal(removeStaple(FILE, OATS), FILE.replace(`${OATS}\n`, ""));
});

test("every change to a line that is not under Staples throws", () => {
  // PANTRY_NOTE is in the file, but under Notes.
  assert.throws(() => markBought(FILE, PANTRY_NOTE, "2026-12-28"), STALE);
  assert.throws(() => stillHave(FILE, PANTRY_NOTE, "2026-12-28"), STALE);
  assert.throws(() => restoreStaple(FILE, PANTRY_NOTE, OATS), STALE);
  assert.throws(() => saveStaple(FILE, PANTRY_NOTE, { name: "Shelf", every: 7, price: 9, store: "Any store", use: "" }), STALE);
  assert.throws(() => removeStaple(FILE, PANTRY_NOTE), STALE);
});

// ---------- meals ----------

test("parseMeals reads the Meals section and skips a line with no meal name", () => {
  const md = `# Food plan

## Rules

- Protein | first

## Meals

- Breakfast | Yogurt bowl | What: Greek yogurt, oats, banana | Time: 2 min | From: 2026-12-28 | Until: 2027-01-03 | How: Scoop the yogurt; add oats ;; slice the banana;
- Dinner
- Snack | Nuts and fruit

## Stores

- Costco | Tempe
`;
  assert.deepEqual(parseMeals(md), [
    {
      slot: "Breakfast",
      name: "Yogurt bowl",
      what: "Greek yogurt, oats, banana",
      time: "2 min",
      from: "2026-12-28",
      until: "2027-01-03",
      how: ["Scoop the yogurt", "add oats", "slice the banana"],
    },
    { slot: "Snack", name: "Nuts and fruit", what: "", time: "", from: null, until: null, how: [] },
  ]);
});

test("mealsOn shows meals from their first day through their last day", () => {
  const meals = [
    { name: "Always", from: null, until: null },
    { name: "Starts today", from: "2026-12-31", until: null },
    { name: "Ends today", from: "2026-12-01", until: "2026-12-31" },
    { name: "Ended yesterday", from: "2026-12-01", until: "2026-12-30" },
  ];
  const { now, coming } = mealsOn(meals, "2026-12-31");
  assert.deepEqual(names(now), ["Always", "Starts today", "Ends today"]);
  assert.deepEqual(names(coming), [], "a meal past its last day is in neither list");
});

test("mealsOn lists coming meals by start date, then file order", () => {
  const meals = [
    { name: "February", from: "2027-02-01", until: null },
    { name: "Tomorrow, first", from: "2027-01-01", until: null },
    { name: "Tomorrow, second", from: "2027-01-01", until: "2027-01-08" },
  ];
  const { now, coming } = mealsOn(meals, "2026-12-31");
  assert.deepEqual(names(now), []);
  assert.deepEqual(names(coming), ["Tomorrow, first", "Tomorrow, second", "February"]);
});
