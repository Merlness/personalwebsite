// The Food tab: what to buy next, the meals, and the list of other things to
// buy. The rules live in food.js and buy-list.js; this file is only their DOM.
// app.js passes in its helpers, so nothing here knows about GitHub or the cache.

import {
  parseStaples, staplePlan, markBought, stillHave, restoreStaple, saveStaple, removeStaple, parseMeals, mealsOn,
} from "./food.js";
import { PRIORITIES, parseBuyList, addItem, updateItem, buyItem, unbuyItem, deleteItem } from "./buy-list.js";
import { costOf, formatPrice, parsePrice } from "./pipe-line.js";
import { dayCount } from "./days.js";

const VIEWS = [["next", "Get next"], ["meals", "Meals"], ["list", "My list"]];
const BOUGHT_SHOWN = 20;
const LATE_DAYS = 3;

const shortDay = new Intl.DateTimeFormat("en-US", { timeZone: "UTC", weekday: "short", month: "short", day: "numeric" });
const dayName = (day) => shortDay.format(new Date(day)).replace(",", "");
const joined = (...parts) => parts.filter(Boolean).join(" · ");

export function createFoodTab({ el, btn, header, h2, offlineNote, setStatus, text, write, today, root, $, files }) {
  let view = "next";
  let offline = false;
  // Lines with a write on the way, and how each box looks until it lands.
  // Another row's write can repaint the list first, and the wait must survive.
  const waiting = new Map();
  // Bought line to the line before it, for undo. Gone after a reload.
  const undo = new Map();
  // Folded parts that are open now: a refresh must not close a recipe.
  const unfolded = new Set();

  function paint(isOffline) {
    offline = isOffline;
    root.replaceChildren();
    ({ next: paintNext, meals: paintMeals, list: paintList })[view]();
  }
  const repaint = () => paint(offline);
  // A second tap can come before GitHub serves the first one, as in buy and
  // undo, so a line that is not there yet is worth another read.
  const send = (path, transform, message) => write(path, transform, message, { retryTransform: true });

  // ---------- shared pieces ----------
  function top(sub) {
    header(root, "Food", VIEWS.find(([key]) => key === view)[1], sub);
    offlineNote(root, offline);
    const seg = el("div", "seg");
    for (const [key, label] of VIEWS) {
      seg.appendChild(btn(label, view === key ? "on" : "", () => { view = key; repaint(); }));
    }
    root.appendChild(seg);
  }
  function fold(cls, key, label) {
    const det = el("details", cls);
    det.open = unfolded.has(key);
    det.ontoggle = () => (det.open ? unfolded.add(key) : unfolded.delete(key));
    det.appendChild(el("summary", "", label));
    return det;
  }
  function online() {
    if (offline) setStatus("Offline. Try again when the network is back.", "err");
    return !offline;
  }
  // The client queues writes, so the other rows stay live while one is saved.
  async function save(item, boxOn, path, transform, message, done) {
    if (!online()) return;
    waiting.set(item.line, boxOn);
    repaint();
    try {
      await send(path, transform, message);
      setStatus(done, "ok");
    } catch (e) {
      setStatus(e.message, "err");
    }
    waiting.delete(item.line);
    repaint();
  }
  // `tap` is the checkbox and `edit` is the body. A row without one leaves it out.
  function row(item, { on = false, tap, edit, meta = [], action }) {
    const wait = waiting.has(item.line);
    const r = el("div", "task" + (wait ? " fading" : ""));
    if (tap) {
      const box = btn("", "box" + ((wait ? waiting.get(item.line) : on) ? " on" : ""), tap);
      box.setAttribute("aria-label", `${on ? "Not bought" : "Bought"}: ${item.name}`);
      box.disabled = wait;
      r.appendChild(box);
    }
    const body = el("div", "task-body");
    body.appendChild(el("div", "task-text", item.name));
    if (meta.length) {
      const line = el("div", "task-meta");
      line.append(...meta);
      body.appendChild(line);
    }
    if (edit && !wait) body.onclick = edit;
    r.appendChild(body);
    if (action) {
      action.disabled = wait;
      r.appendChild(action);
    }
    return r;
  }
  function rows(parent, items, toRow) {
    const list = el("div");
    for (const i of items) list.appendChild(toRow(i));
    parent.appendChild(list);
  }

  // ---------- Get next ----------
  function buyStaple(item) {
    const day = today();
    save(item, true, files.staples, (md) => {
      const at = parseStaples(md).findIndex((s) => s.line === item.line);
      const out = markBought(md, item.line, day);
      // Safe to note before the write lands: a line that never reaches the
      // file matches no row.
      undo.set(parseStaples(out)[at].line, item.line);
      return out;
    }, `food: bought ${item.name}`, "Bought. Tap it again to undo.");
  }
  function undoStaple(item) {
    save(item, false, files.staples, (md) => restoreStaple(md, item.line, undo.get(item.line)), `food: not bought ${item.name}`, "Back on the list");
  }
  function keepStaple(item) {
    const day = today();
    save(item, false, files.staples, (md) => stillHave(md, item.line, day), `food: still have ${item.name}`, "OK. Off this list for 3 days.");
  }
  const priceSpan = (item) => el("span", "", formatPrice(item.price) || "no price");

  function nextRow(item) {
    const meta = [priceSpan(item), el("span", "", `lasts ${dayCount(item.every)}`)];
    if (item.use) meta.push(el("span", "chip", item.use));
    if (item.bought && item.days < -LATE_DAYS) meta.push(el("span", "due overdue", `ran out about ${dayCount(-item.days)} ago`));
    return row(item, {
      tap: () => buyStaple(item),
      edit: () => stapleSheet.open(item),
      meta,
      action: btn("Still have it", "text-link", () => keepStaple(item)),
    });
  }
  function homeRow(item) {
    const when = item.due === item.from ? `starts ${dayName(item.from)}` : `about ${dayCount(item.days)} left`;
    return row(item, { edit: () => stapleSheet.open(item), meta: [el("span", "", when)] });
  }

  function paintNext() {
    const staples = parseStaples(text(files.staples));
    const plan = staplePlan(staples, today());
    const n = plan.next.length;
    const things = `${n} ${n === 1 ? "thing" : "things"}${plan.cost ? `, about ${formatPrice(plan.cost)}` : ""}.`;
    const noPrice = plan.unpriced ? ` ${plan.unpriced} ${plan.unpriced === 1 ? "has" : "have"} no price.` : "";
    top(n ? things + noPrice : "");

    // Without the line from before the tap there is no undo, only food at home.
    const undoable = plan.boughtToday.filter((i) => undo.has(i.line));
    const home = [...plan.boughtToday.filter((i) => !undo.has(i.line)), ...plan.home];

    if (!n) root.appendChild(el("p", "muted", staples.length ? "Nothing to buy. You have food at home." : "No food in the plan yet."));
    for (const s of plan.stores) {
      root.appendChild(el("div", "section-h", joined(s.store, s.cost && formatPrice(s.cost))));
      rows(root, s.items, nextRow);
    }
    if (undoable.length) {
      root.appendChild(el("div", "section-h", "Bought today"));
      rows(root, undoable, (i) => row(i, { on: true, tap: () => undoStaple(i), meta: [priceSpan(i)] }));
    }
    if (plan.soon.length) {
      const { cost } = costOf(plan.soon);
      h2(root, "Coming up", cost ? formatPrice(cost) : "");
      rows(root, plan.soon, (i) => row(i, {
        tap: () => buyStaple(i),
        edit: () => stapleSheet.open(i),
        meta: [el("span", "", `in ${dayCount(i.days)}`), priceSpan(i)],
      }));
    }
    if (home.length) {
      const det = fold("more", "home", `At home · ${home.length}`);
      rows(det, home, homeRow);
      root.appendChild(det);
    }
    if (plan.weekly) {
      const line = el("p", "muted", `The full plan costs about ${formatPrice(Math.round(plan.weekly))} a week.`);
      line.style.marginTop = "18px";
      root.appendChild(line);
    }
    const links = el("div", "link-row");
    links.appendChild(btn("Add a food", "text-link", () => stapleSheet.open(null)));
    root.appendChild(links);
  }

  // ---------- Meals ----------
  function mealCard(meal) {
    const card = el("div", "card");
    card.appendChild(el("div", "eyebrow", meal.slot));
    const name = el("div", "person-name", meal.name);
    name.style.marginTop = "4px";
    card.appendChild(name);
    if (meal.time) {
      const meta = el("div", "task-meta");
      meta.appendChild(el("span", "chip", meal.time));
      card.appendChild(meta);
    }
    if (meal.what) card.appendChild(el("p", "person-why", meal.what));
    if (meal.how.length) {
      const det = fold("draft", `${meal.slot} ${meal.name}`, "How to make it");
      const steps = el("ol", "steps");
      for (const step of meal.how) steps.appendChild(el("li", "", step));
      det.appendChild(steps);
      card.appendChild(det);
    }
    return card;
  }

  function paintMeals() {
    top("");
    const { now, coming } = mealsOn(parseMeals(text(files.foodPlan)), today());
    if (!now.length && !coming.length) root.appendChild(el("p", "muted", "No meals in the plan yet."));
    const cards = el("div");
    cards.style.marginTop = "10px";
    for (const meal of now) cards.appendChild(mealCard(meal));
    root.appendChild(cards);
    if (coming.length) {
      h2(root, "Starts later");
      rows(root, coming, (meal) => row(meal, { meta: [el("span", "chip", meal.slot), el("span", "", `from ${dayName(meal.from)}`)] }));
    }
  }

  // ---------- My list ----------
  function listRow(item, options) {
    const meta = [formatPrice(item.price), item.note].filter(Boolean).map((t) => el("span", "", t));
    return row(item, { ...options, meta });
  }

  function paintList() {
    const list = parseBuyList(text(files.shopping));
    top(PRIORITIES.filter((p) => list[p].length).map((p) => `${list[p].length} ${p.toLowerCase()}`).join(", "));
    const addBtn = btn("Add something to buy", "btn dark wide", () => buySheet.open(null));
    addBtn.style.marginTop = "10px";
    root.appendChild(addBtn);
    for (const p of PRIORITIES) {
      const { cost } = costOf(list[p]);
      root.appendChild(el("div", "section-h", joined(p, String(list[p].length), cost && formatPrice(cost))));
      if (!list[p].length) root.appendChild(el("p", "muted", "Nothing here."));
      rows(root, list[p], (i) => listRow(i, {
        tap: () => {
          const day = today();
          save(i, true, files.shopping, (md) => buyItem(md, i.line, day), `buy: bought ${i.name}`, "Bought");
        },
        edit: () => buySheet.open(i),
      }));
    }
    if (list.bought.length) {
      const det = fold("more", "bought", `Bought · ${list.bought.length}`);
      rows(det, list.bought.slice(0, BOUGHT_SHOWN), (i) => listRow(i, {
        on: true,
        tap: () => save(i, false, files.shopping, (md) => unbuyItem(md, i.line), `buy: not bought ${i.name}`, `Back in ${i.priority}`),
      }));
      root.appendChild(det);
    }
  }

  // ---------- sheets ----------
  // Both sheets work the same way and differ in their fields and their file.
  // `fill` puts an item in the form, and `read` takes the fields back out.
  function sheet(id, { path, tag, noun, fill, read, put, remove }) {
    const part = (name) => $(id + name);
    const buttons = ["Cancel", "Delete", "Save"].map(part);
    let item = null;
    const close = () => part("Sheet").classList.add("hidden");
    async function run(transform, message, done) {
      part("Err").textContent = "";
      for (const b of buttons) b.disabled = true;
      try {
        await send(path, transform, message);
        close();
        setStatus(done, "ok");
        repaint();
      } catch (e) {
        // The sheet covers the status line, so say it in both places.
        part("Err").textContent = e.message;
        setStatus(e.message, "err");
      } finally {
        for (const b of buttons) b.disabled = false;
      }
    }
    part("Cancel").onclick = close;
    part("Delete").onclick = () => {
      if (!confirm(`Delete this ${noun}? It stays in git history.`)) return;
      const { line, name } = item;
      run((md) => remove(md, line), `${tag}: removed ${name}`, "Deleted");
    };
    part("Save").onclick = () => {
      const line = item ? item.line : null;
      const fields = read();
      if (fields.price.trim() && parsePrice(fields.price) === null) {
        part("Err").textContent = "Type the price as a number";
        return;
      }
      // Try it on our own copy first: a missing name must show at once, not
      // after the retries of a real write.
      try {
        put(text(path), line, fields);
      } catch (e) {
        part("Err").textContent = e.message;
        return;
      }
      run((md) => put(md, line, fields), `${tag}: ${item ? "edited" : "added"} ${fields.name}`, "Saved");
    };
    return {
      open(next) {
        if (!online()) return;
        item = next;
        part("Title").textContent = `${item ? "Edit" : "New"} ${noun}`;
        part("Err").textContent = "";
        part("Delete").classList.toggle("hidden", !item);
        fill(item || {});
        part("Sheet").classList.remove("hidden");
      },
    };
  }

  const stapleSheet = sheet("staple", {
    path: files.staples,
    tag: "food",
    noun: "food",
    fill(item) {
      $("sName").value = item.name ?? "";
      $("sEvery").value = item.every ?? "";
      $("sPrice").value = item.price ?? "";
      $("sStore").value = item.store ?? "";
      $("sUse").value = item.use ?? "";
    },
    read: () => ({ name: $("sName").value, every: $("sEvery").value, price: $("sPrice").value, store: $("sStore").value, use: $("sUse").value }),
    put: saveStaple,
    remove: removeStaple,
  });

  let priority = "Soon";
  const kinds = PRIORITIES.map((p) => btn(p, "", () => pickPriority(p)));
  $("buyKinds").append(...kinds);
  function pickPriority(p) {
    priority = p;
    for (const b of kinds) b.classList.toggle("on", b.textContent === p);
  }
  const buySheet = sheet("buy", {
    path: files.shopping,
    tag: "buy",
    noun: "item",
    fill(item) {
      $("bName").value = item.name ?? "";
      $("bPrice").value = item.price ?? "";
      $("bNote").value = item.note ?? "";
      pickPriority(item.priority ?? "Soon");
    },
    read: () => ({ name: $("bName").value, priority, price: $("bPrice").value, note: $("bNote").value }),
    put: (md, line, fields) => (line === null ? addItem(md, fields, today()) : updateItem(md, line, fields)),
    remove: deleteItem,
  });

  return { paint };
}
