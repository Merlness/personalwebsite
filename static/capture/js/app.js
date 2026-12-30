// UI shell for the organizer PWA ("Casa"). Parsing, formatting, and API
// logic live in the tested modules; this file only wires the DOM to them.
//
// One job per surface: Discord nags, Gmail sends, this app shows the day and
// takes the taps, and the life-organizer repo is the record. The app never
// pings and never sends anything for Merl.

import { parseTasks, addTask, completeTask, updateTask, deleteTask, effectivePriority, parkedTasks, bringBack, dropTask } from "./tasks-model.js";
import { buildEntry, insertUnderUnprocessed, insertAllUnderUnprocessed } from "./capture-entry.js";
import { extractPhoneCard, weekAhead } from "./workout-view.js";
import { parseWorkoutPlan, parseExercise, dayLabel, buildLedgerEntry, upsertLedgerEntry, weekSessions, loggedOn } from "./workout-log.js";
import { GitHubClient } from "./github-api.js";
import { streamAgent, signedIn } from "./agent-client.js";
import { briefDateToday, parseDailyBrief } from "./daily-brief.js";
import { parseContacted, contactFor, appendContact, phoenixStamp } from "./contacted.js";
import { TARGETS, weekScore, moneyLine, appendMoney, parseMoney } from "./score.js";
import { parseThreads, reachList } from "./threads.js";
import { parseDrafts } from "./drafts.js";
import { ladder, afterLine, taskTitle } from "./now.js";
import { createNoteQueue } from "./note-queue.js";
import { createFoodTab } from "./food-tab.js";
import { parseBoard } from "./board.js";
import { createBoardCard, nextMovesCard } from "./board-card.js";

// The server pins the repo too (captureapi/proxy.go). Nothing here is a
// setting any more: one phone, one API, one repo.
const API_BASE = "https://merl-personal-api.fly.dev";
const REPO = { owner: "Merlness", repo: "life-organizer", branch: "main" };
const FILES = {
  tasks: "tasks.md",
  inbox: "inbox.md",
  brief: "pulse/daily-brief.md",
  contacted: "pulse/contacted.md",
  workoutCapture: "pulse/workout-capture.md",
  todayWorkout: "pulse/today-workout.md",
  ledger: "pulse/workout-ledger.md",
  program: "pulse/workout-program.md",
  score: "pulse/score.md",
  money: "pulse/money-log.md",
  drafts: "pulse/today-drafts.md",
  staples: "pulse/food-staples.md",
  foodPlan: "pulse/food-plan.md",
  shopping: "pulse/shopping.md",
  board: "pulse/board.md",
};
const FOOD_FILES = [FILES.staples, FILES.foodPlan, FILES.shopping];
const LS = { token: "capture.appToken", queue: "capture.queue", cache: "capture.filecache", workout: "capture.workoutState", notNow: "capture.notnow" };
const SECTIONS = ["Business", "Personal", "Financial"];
const PRI_ORDER = { High: 0, Medium: 1, Low: 2 };
const GMAIL_WEB = "https://mail.google.com/mail/?authuser=merl@bennusystems.com";
// On Android, an intent link hands the tap to the Gmail app itself. Chrome
// falls back to the web inbox when the app does not take it. Google offers
// no supported way to open one thread or draft inside the Android app, so
// this opens the app; the day's five are starred and labeled @Today there.
const IS_ANDROID = /Android/i.test(navigator.userAgent);
const GMAIL_APP = IS_ANDROID
  ? "intent://mail.google.com/mail/#Intent;scheme=https;package=com.google.android.gm;S.browser_fallback_url=" + encodeURIComponent(GMAIL_WEB) + ";end"
  : GMAIL_WEB;
const THREADS = "pulse/threads.md";
const REACH_KEY = "capture.reach";

let token = null;
let gh = null;
let ready = false;
let sheetCtx = { mode: "add" };
let taskView = "due";

const $ = (id) => document.getElementById(id);
const today = () => briefDateToday();
const clockNow = () => phoenixStamp().slice(11);

function el(tag, cls, text) {
  const e = document.createElement(tag);
  if (cls) e.className = cls;
  if (text !== undefined) e.textContent = text;
  return e;
}
function btn(label, cls, onclick) {
  const b = el("button", cls, label);
  b.onclick = (ev) => { ev.stopPropagation(); onclick(b); };
  return b;
}

// Small line icons on the action buttons, the way demo A had them.
const ICONS = {
  mail: '<rect x="3" y="5" width="18" height="14" rx="2"/><path d="m4 7 8 6 8-6"/>',
  check: '<path d="m5 12 4 4 10-10"/>',
  skip: '<path d="M5 12h14M13 6l6 6-6 6"/>',
  copy: '<rect x="9" y="9" width="11" height="11" rx="2"/><path d="M5 15V6a2 2 0 0 1 2-2h9"/>',
  arrow: '<path d="M7 17 17 7M7 7h10v10"/>',
};
function icon(name) {
  const ns = "http://www.w3.org/2000/svg";
  const svg = document.createElementNS(ns, "svg");
  svg.setAttribute("viewBox", "0 0 24 24");
  svg.setAttribute("width", "15");
  svg.setAttribute("height", "15");
  svg.setAttribute("fill", "none");
  svg.setAttribute("stroke", "currentColor");
  svg.setAttribute("stroke-width", "2");
  svg.setAttribute("stroke-linecap", "round");
  svg.setAttribute("stroke-linejoin", "round");
  svg.setAttribute("aria-hidden", "true");
  svg.innerHTML = ICONS[name];
  return svg;
}
function iconBtn(name, label, cls, onclick) {
  const b = btn(label, cls, onclick);
  b.prepend(icon(name));
  return b;
}
function iconLink(name, label, href) {
  const a = el("a", "btn", label);
  a.prepend(icon(name));
  a.href = href;
  a.target = "_blank";
  a.rel = "noopener noreferrer";
  return a;
}

// ---------- token ----------
// Older installs kept the app token in capture.keys next to an apiBase
// setting. Only that pairing was an app token; a bare key there was a GitHub
// token for the removed direct mode, and is dropped.
function loadToken() {
  const t = localStorage.getItem(LS.token);
  if (t) return t;
  try {
    const settings = JSON.parse(localStorage.getItem("capture.settings")) || {};
    const keys = JSON.parse(localStorage.getItem("capture.keys")) || {};
    if (settings.apiBase && keys.gh) {
      localStorage.setItem(LS.token, keys.gh);
      return keys.gh;
    }
  } catch {}
  return null;
}
function forgetOldKeys() {
  for (const k of ["capture.keys", "capture.vault", "capture.settings"]) localStorage.removeItem(k);
}

// ---------- file cache (stale-while-revalidate) ----------
function cacheGet() {
  try { return JSON.parse(localStorage.getItem(LS.cache)) || {}; } catch { return {}; }
}
function cachePut(path, content) {
  const c = cacheGet();
  c[path] = { content, at: Date.now() };
  try { localStorage.setItem(LS.cache, JSON.stringify(c)); } catch {}
}
// Right after a write, trust our own copy: the Contents API can serve a
// stale read and visually undo the tap.
const recentWrites = {};
function noteWritten(path, content) {
  recentWrites[path] = { content, at: Date.now() };
  cachePut(path, content);
}
function cached(path) {
  const w = recentWrites[path];
  if (w && Date.now() - w.at < 60000) return w.content;
  const c = cacheGet()[path];
  return c ? c.content : null;
}
const text = (path) => cached(path) ?? "";

async function readFile(path) {
  const w = recentWrites[path];
  if (w && Date.now() - w.at < 60000) return w.content;
  try {
    const f = await gh.getFile(path);
    cachePut(path, f.content);
    return f.content;
  } catch (e) {
    // A file the bot has not created yet (score, money log) reads as empty.
    if (/\(404\)/.test(e.message)) { cachePut(path, ""); return ""; }
    noteAuthFailure(e);
    throw e;
  }
}

// Paint from the cache now, fetch, paint again. Returns whether the network
// copy arrived, so a tab can say it is showing a saved copy.
async function withFiles(paths, paint) {
  paint(false);
  const got = await Promise.allSettled(paths.map(readFile));
  const offline = got.some((g) => g.status === "rejected");
  paint(offline);
}

async function write(path, transform, message, opts) {
  const written = await gh.mutateFile(path, transform, message, opts);
  noteWritten(path, written);
  return written;
}

// ---------- status ----------
let statusTimer;
function setStatus(msg, cls = "") {
  clearTimeout(statusTimer);
  const s = $("status");
  s.textContent = msg;
  s.className = "status " + cls;
  if (msg) statusTimer = setTimeout(() => { s.textContent = ""; s.className = "status"; }, 4000);
}

// ---------- tabs ----------
const TABS = ["today", "people", "tasks", "food", "workout", "score"];
const LOADERS = {};
function activeTab() { return TABS.find((t) => !$(`tab-${t}`).classList.contains("hidden")); }
function showTab(name, { push = true } = {}) {
  if (!TABS.includes(name)) name = "today";
  for (const t of TABS) {
    $(`tab-${t}`).classList.toggle("hidden", t !== name);
    $(`nav-${t}`).classList.toggle("active", t === name);
  }
  $(`nav-${name}`).classList.remove("changed");
  $("fab").classList.toggle("hidden", name !== "tasks");
  $("noteBtn").textContent = name === "workout" ? "Log" : "Note";
  if (push && location.hash !== "#" + name) history.replaceState(null, "", "#" + name);
  window.scrollTo(0, 0);
  lastRefresh = Date.now();
  if (ready) LOADERS[name]();
}
for (const t of TABS) $(`nav-${t}`).onclick = () => showTab(t);
window.addEventListener("hashchange", () => showTab(location.hash.slice(1), { push: false }));

function tabForPath(path) {
  if (path === FILES.tasks || path === FILES.inbox) return "tasks";
  if (path === FILES.brief || path === FILES.board) return "today";
  if (path === FILES.contacted) return "people";
  if (path === FILES.score || path === FILES.money) return "score";
  if (FOOD_FILES.includes(path)) return "food";
  if (path.startsWith("pulse/workout") || path === FILES.todayWorkout) return "workout";
  return null;
}
function markChanged(tab) {
  if (!tab) return;
  if (tab === activeTab()) { LOADERS[tab](); return; }
  $(`nav-${tab}`).classList.add("changed");
}
function refreshActive() {
  lastRefresh = Date.now();
  LOADERS[activeTab()]();
}

// ---------- shared pieces ----------
function initials(name) {
  return name.replace(/\(.*?\)/g, "").split(/\s+/).filter(Boolean).slice(0, 2).map((w) => w[0].toUpperCase()).join("");
}
function brief() {
  return parseDailyBrief(text(FILES.brief));
}
function briefNote(b) {
  if (!b) return "No morning brief yet.";
  return b.date === today() ? "" : `Showing the brief from ${b.date}. The morning run has not written today's yet.`;
}
function header(root, eyebrow, title, sub, big) {
  root.appendChild(el("div", "eyebrow", eyebrow));
  const h = el("h1", "title" + (big ? " big" : ""));
  title.split("\n").forEach((line, i) => { if (i) h.appendChild(el("br")); h.appendChild(document.createTextNode(line)); });
  root.appendChild(h);
  if (sub) root.appendChild(el("p", "sub", sub));
}
function h2(root, label, aside) {
  const h = el("div", "h2");
  h.appendChild(el("span", "", label));
  if (aside) h.appendChild(el("span", "aside", aside));
  root.appendChild(h);
}
function offlineNote(root, offline) {
  if (offline) root.appendChild(el("div", "offline-note", "Saved copy. The network did not answer."));
}
function pct(n, of) { return Math.max(0, Math.min(100, Math.round((n / of) * 100))); }
function tile(k, n, of, ofLabel, onclick) {
  const t = el("button", "tile");
  t.appendChild(el("div", "k", k));
  const num = el("div", "n", n);
  num.appendChild(el("small", "", " " + ofLabel));
  t.appendChild(num);
  const bar = el("div", "bar");
  const fill = el("i");
  fill.style.width = pct(Number(String(n).replace(/[$,]/g, "")), of) + "%";
  bar.appendChild(fill);
  t.appendChild(bar);
  t.onclick = onclick;
  return t;
}
function money$(n) {
  return "$" + Math.round(n).toLocaleString("en-US");
}
function workoutInfo() {
  const tw = text(FILES.todayWorkout);
  const b = brief();
  const active = tw ? extractPhoneCard(tw).activeDay : null;
  const label = b && b.date === today() && b.workout ? b.workout.replace(/\s*Week:.*$/, "").replace(/\.$/, "") : null;
  return {
    name: label || (active ? active.replace(/\s*\(.*\)\s*$/, "") : null),
    activeDay: active,
    week: weekSessions(text(FILES.ledger), today()),
    loggedToday: loggedOn(text(FILES.ledger), today()),
  };
}

// ---------- people actions ----------
async function markContact(pick, how, doneMsg) {
  try {
    await write(FILES.contacted, (md) => appendContact(md, { name: pick.name, how }), `contacted: ${pick.name}`);
    setStatus(doneMsg, "ok");
  } catch (e) {
    setStatus(e.message, "err");
  }
  LOADERS[activeTab()]();
}
function gmailAppLink(label = "Open the Gmail app") {
  const a = el("a", "text-link", label);
  a.href = GMAIL_APP;
  if (!IS_ANDROID) { a.target = "_blank"; a.rel = "noopener noreferrer"; }
  return a;
}

// The draft the morning run wrote for this person today, if any.
function draftFor(name) {
  const d = parseDrafts(text(FILES.drafts));
  return d.date === today() ? d.byName[name.toLowerCase()] || null : null;
}
async function copyDraft(draft) {
  try {
    await navigator.clipboard.writeText(draft.body);
    setStatus("Draft copied. Paste it anywhere.", "ok");
  } catch {
    setStatus("Copy did not work here. Long-press the text instead.", "err");
  }
}

function personActions(pick) {
  const row = el("div", "actions");
  const draft = draftFor(pick.name);
  const link = (draft && draft.link) || pick.link;
  if (link) row.appendChild(iconLink("mail", draft && draft.draftId ? "Open draft" : "Open in Gmail", link));
  if (draft && draft.body) row.appendChild(iconBtn("copy", "Copy", "btn", () => copyDraft(draft)));
  row.appendChild(iconBtn("check", "Sent", "btn dark", (b) => {
    b.disabled = true;
    markContact(pick, "sent, tapped Sent in the app", `${pick.name.split(" ")[0]} is done. Nice.`);
  }));
  row.appendChild(iconBtn("skip", "Skip", "btn ghost", (b) => {
    const reason = prompt(`Why skip ${pick.name.split(" ")[0]} today? (optional)`);
    if (reason === null) return;
    b.disabled = true;
    markContact(pick, reason.trim() ? `skipped, ${reason.trim()}` : "skipped", "Skipped for today");
  }));
  return row;
}
function personCard(pick, contact, mint) {
  const card = el("div", "card" + (mint ? " mint" : "") + (contact ? " done" : ""));
  const top = el("div", "person");
  top.appendChild(el("div", "avatar", initials(pick.name)));
  const body = el("div", "person-body");
  const nameRow = el("div", "wo-head");
  nameRow.appendChild(el("span", "person-name", pick.name));
  if (contact) nameRow.appendChild(el("span", "tag " + (contact.skipped ? "skip" : "sent"), contact.skipped ? "Skipped" : `Sent ${contact.time}`.trim()));
  body.appendChild(nameRow);
  body.appendChild(el("p", "person-why", pick.summary));
  if (contact && contact.skipped && contact.note.replace(/^skipped,?\s*/i, "")) {
    body.appendChild(el("p", "muted small", contact.note));
  }
  const draft = contact ? null : draftFor(pick.name);
  if (draft && draft.body) {
    const det = el("details", "draft");
    det.appendChild(el("summary", "", draft.subject ? `Draft: ${draft.subject}` : "Draft"));
    if (draft.to) det.appendChild(el("div", "muted small", `To ${draft.to}`));
    det.appendChild(el("div", "draft-body", draft.body));
    body.appendChild(det);
  }
  top.appendChild(body);
  card.appendChild(top);
  if (!contact) card.appendChild(personActions(pick));
  return card;
}

// ---------- tasks ----------
function openTasks(md) {
  return parseTasks(md).sections.filter((s) => SECTIONS.includes(s.name)).flatMap((s) => s.tasks.filter((t) => !t.done));
}
function dueTasks(md) {
  const d = today();
  return openTasks(md)
    .filter((t) => t.due && t.due <= d)
    .sort((a, b) => (a.due < b.due ? -1 : a.due > b.due ? 1 : PRI_ORDER[effectivePriority(a, d)] - PRI_ORDER[effectivePriority(b, d)]));
}
function taskRow(t, offline) {
  const d = today();
  const row = el("div", "task");
  const box = el("button", "box");
  box.setAttribute("aria-label", "Done: " + t.text.slice(0, 60));
  box.onclick = async (ev) => {
    ev.stopPropagation();
    if (offline) { setStatus("Offline. Try again when the network is back.", "err"); return; }
    box.disabled = true;
    box.classList.add("on");
    row.classList.add("fading");
    try {
      await write(FILES.tasks, (c) => completeTask(c, t.line, d), `task: complete "${t.text.slice(0, 50)}"`);
      setStatus("Done and archived", "ok");
      LOADERS[activeTab()]();
    } catch (e) {
      box.disabled = false;
      box.classList.remove("on");
      row.classList.remove("fading");
      setStatus(e.message, "err");
    }
  };
  row.appendChild(box);
  const body = el("div", "task-body");
  body.appendChild(richText("task-text", t.text));
  const meta = el("div", "task-meta");
  const pri = effectivePriority(t, d);
  meta.appendChild(el("span", "chip " + pri.toLowerCase(), pri));
  meta.appendChild(el("span", "", t.section));
  if (t.due) {
    const overdue = t.due < d;
    meta.appendChild(el("span", "due" + (overdue ? " overdue" : ""), overdue ? `overdue, was due ${t.due}` : t.due === d ? "due today" : `due ${t.due}`));
  }
  body.appendChild(meta);
  body.onclick = () => { if (!offline) openTaskSheet(t); };
  row.appendChild(body);
  return row;
}

// Task lines use **bold** for the lead phrase. Show it as bold, never as stars.
function richText(cls, raw) {
  const div = el("div", cls);
  raw.split("**").forEach((part, i) => {
    if (!part) return;
    div.appendChild(i % 2 ? el("strong", "", part) : document.createTextNode(part));
  });
  return div;
}

// ---------- Today ----------
function greeting() {
  const h = Number(new Intl.DateTimeFormat("en-US", { timeZone: "America/Phoenix", hour: "numeric", hour12: false }).format(new Date()));
  return h < 12 ? "Good morning" : h < 17 ? "Good afternoon" : "Good evening";
}
function dateLine() {
  return new Intl.DateTimeFormat("en-US", { timeZone: "America/Phoenix", weekday: "long", month: "long", day: "numeric" }).format(new Date());
}

LOADERS.today = () => withFiles(
  [FILES.brief, FILES.contacted, FILES.drafts, FILES.tasks, FILES.todayWorkout, FILES.ledger, FILES.score, FILES.money, FILES.board],
  paintToday,
);

const boardCard = createBoardCard({ el, iconLink });
const scoreBoardCard = createBoardCard({ el, iconLink });

// "Not now" hides one move until tomorrow. It lives on this phone only.
function notNow() {
  try {
    const x = JSON.parse(localStorage.getItem(LS.notNow));
    return x && x.day === today() ? x.keys : [];
  } catch { return []; }
}
function notNowBtn(key) {
  return btn("Not now", "btn ghost", () => {
    localStorage.setItem(LS.notNow, JSON.stringify({ day: today(), keys: [...new Set([...notNow(), key])] }));
    setStatus("Moved to tomorrow", "ok");
    LOADERS.today();
  });
}
function phoenixMinutes() {
  const [h, m] = clockNow().split(":").map(Number);
  return h * 60 + m;
}
// Friday's parked item: the brief names it by title, the task file holds it.
function parkedCheckTask(check, md) {
  const want = check.title.toLowerCase();
  const task = parkedTasks(md).find((t) => t.text.toLowerCase().includes(want));
  return task ? { ...check, task } : null;
}
// The day's moves in order. The clock and the files decide; Merl does not.
function todayMoves() {
  const b = brief();
  const d = today();
  const fresh = !!b && b.date === d;
  const contacted = text(FILES.contacted);
  const md = text(FILES.tasks);
  const wo = workoutInfo();
  return ladder({
    today: d,
    minutes: phoenixMinutes(),
    openPeople: fresh ? b.picks.filter((p) => !contactFor(contacted, d, p.name)) : [],
    tasks: openTasks(md),
    workout: { name: wo.name, loggedToday: wo.loggedToday, week: wo.week },
    money: { action: fresh && !/^(none|nothing|no money)\b/i.test(b.money) ? b.money : "", loggedToday: parseMoney(text(FILES.money)).some((x) => x.day === d) },
    parkedCheck: fresh && b.parkedCheck ? parkedCheckTask(b.parkedCheck, md) : null,
    skipped: notNow(),
  });
}
function dueLabel(due) {
  const d = today();
  if (due === d) return "Due today";
  const days = Math.round((Date.parse(due) - Date.parse(d)) / 86400000);
  const name = new Intl.DateTimeFormat("en-US", { timeZone: "UTC", weekday: "long" }).format(new Date(due + "T12:00:00Z"));
  if (days === 1) return "Due tomorrow";
  if (days > 1) return `Due ${name}`;
  return `Was due ${name}, ${new Intl.DateTimeFormat("en-US", { timeZone: "UTC", month: "short", day: "numeric" }).format(new Date(due + "T12:00:00Z"))}`;
}
async function taskWrite(b, transform, message, okMsg) {
  b.disabled = true;
  try {
    await write(FILES.tasks, transform, message);
    setStatus(okMsg, "ok");
  } catch (e) {
    b.disabled = false;
    setStatus(e.message, "err");
  }
  LOADERS[activeTab()]();
}
// One task as one move: the lead phrase big, the rest folded away.
function taskMove(m, offline) {
  const t = m.task;
  const card = el("div", "card mint");
  card.appendChild(el("div", "eyebrow", dueLabel(t.due)));
  const title = taskTitle(t.text);
  card.appendChild(el("div", "person-name", title));
  const rest = t.text.replace(/\*\*/g, "").replace(/\s+/g, " ").trim();
  if (rest.length > title.length + 2) {
    const det = el("details", "draft");
    det.appendChild(el("summary", "", "Details"));
    det.appendChild(richText("draft-body", t.text));
    card.appendChild(det);
  }
  const row = el("div", "actions");
  const url = t.text.match(/https:\/\/[^\s)`\]]+/)?.[0];
  if (url) {
    try { row.appendChild(iconLink("arrow", `Open ${new URL(url).hostname.replace(/^www\./, "")}`, url)); } catch { /* not a link */ }
  }
  row.appendChild(iconBtn("check", "Done", "btn dark", (b) => {
    if (offline) { setStatus("Offline. Try again when the network is back.", "err"); return; }
    taskWrite(b, (c) => completeTask(c, t.line, today()), `task: complete "${t.text.slice(0, 50)}"`, "Done and archived");
  }));
  row.appendChild(notNowBtn(m.key));
  card.appendChild(row);
  return card;
}
function moveCard(m, offline) {
  if (m.kind === "person") return personCard(m.pick, null, true);
  if (m.kind === "deadline" || m.kind === "overdue") return taskMove(m, offline);
  const card = el("div", "card mint");
  const row = el("div", "actions");
  if (m.kind === "workout") {
    card.appendChild(el("div", "person-name", "Train now"));
    card.appendChild(el("p", "person-why", `${m.workout.name}. About 90 minutes door to door. Week: ${m.workout.week} of 3.`));
    row.appendChild(btn("Open the workout", "btn dark", () => showTab("workout")));
    row.appendChild(notNowBtn(m.key));
  } else if (m.kind === "money") {
    card.appendChild(el("div", "person-name", "Money move"));
    card.appendChild(richText("person-why", m.action));
    row.appendChild(btn("Log it", "btn dark", openMoneySheet));
    row.appendChild(notNowBtn(m.key));
  } else if (m.kind === "parked") {
    const t = m.task;
    card.appendChild(el("div", "eyebrow", "Parked, and something changed"));
    card.appendChild(el("div", "person-name", taskTitle(t.text)));
    if (m.why) card.appendChild(el("p", "person-why", m.why));
    row.appendChild(btn("Bring back", "btn dark", (b) => taskWrite(b, (c) => bringBack(c, t.line, today()), `task: bring back "${t.text.slice(0, 50)}"`, "Back on the list, due in 3 days")));
    row.appendChild(notNowBtn(m.key)).textContent = "Keep parked";
    row.appendChild(btn("Drop", "btn ghost", (b) => {
      if (!confirm("Drop this one for good? It moves to Dropped. Nothing is deleted.")) return;
      taskWrite(b, (c) => dropTask(c, t.line, today()), `task: drop "${t.text.slice(0, 50)}"`, "Dropped");
    }));
  }
  card.appendChild(row);
  return card;
}

function paintToday(offline) {
  const root = $("tab-today");
  root.replaceChildren();
  const weekday = dateLine().split(",")[0];
  header(root, dateLine(), `${greeting()},\nMerl.`, `Your ${weekday}, one move at a time.`, true);
  offlineNote(root, offline);
  root.appendChild(boardCard(parseBoard(text(FILES.board)), today()));

  const b = brief();
  const d = today();
  const fresh = !!b && b.date === d;
  const moves = todayMoves();

  // One move. The clock picks it; Done, Sent, Skip, or Not now brings the next.
  h2(root, "Now");
  if (moves.length) {
    root.appendChild(moveCard(moves[0], offline));
    const after = afterLine(moves);
    if (after) root.appendChild(el("p", "muted small", after));
  } else {
    const card = el("div", "card mint");
    card.appendChild(el("p", "person-why", fresh ? "Nothing is owed right now. You are free." : "Today's first move is on its way. The morning run writes the list at 8:00."));
    root.appendChild(card);
  }

  const contacted = text(FILES.contacted);
  const s = weekScore({ scoreMd: text(FILES.score), contactedMd: contacted, ledgerMd: text(FILES.ledger), moneyMd: text(FILES.money), today: d });
  const month = new Intl.DateTimeFormat("en-US", { timeZone: "America/Phoenix", month: "short" }).format(new Date());
  const tiles = el("div", "tiles");
  tiles.appendChild(tile("People today", String(s.peopleToday), TARGETS.peopleDay, "/ 5", () => showTab("people")));
  tiles.appendChild(tile("Workouts", String(s.workoutsWeek), TARGETS.workoutsWeek, "/ 3-4", () => showTab("workout")));
  tiles.appendChild(tile(`${month} money`, money$(s.moneyMonth), TARGETS.moneyMonth, "/ $4k", () => showTab("score")));
  root.appendChild(tiles);

  // Everything else is folded away. Nothing in here needs a decision.
  const wo = workoutInfo();
  const due = dueTasks(text(FILES.tasks));
  const more = el("details", "more");
  more.appendChild(el("summary", "", "More"));
  const plan = el("div");
  if (wo.name) plan.appendChild(planRow("◆", wo.name, wo.loggedToday ? `Logged today · week ${wo.week} of 3` : `Planned session · about 45 min · week ${wo.week} of 3`, () => showTab("workout")));
  if (fresh && b.money) plan.appendChild(planRow("$", "Money move", b.money, () => showTab("score")));
  plan.appendChild(planRow("◎", "Review the score", "People, training, and money this week", () => showTab("score")));
  more.appendChild(plan);
  if (due.length) {
    h2(more, "Due or overdue", String(due.length));
    const list = el("div");
    for (const t of due.slice(0, 6)) list.appendChild(taskRow(t, offline));
    more.appendChild(list);
  }
  const links = el("div", "link-row");
  links.appendChild(btn("All tasks", "text-link", () => { taskView = "all"; showTab("tasks"); }));
  links.appendChild(gmailAppLink());
  more.appendChild(links);
  root.appendChild(more);
}
function planRow(icon, title, sub, onclick) {
  const r = el("button", "plan-row");
  r.appendChild(el("span", "plan-ico", icon));
  const m = el("span", "plan-main");
  m.appendChild(el("b", "", title));
  m.appendChild(el("span", "", sub));
  r.appendChild(m);
  r.appendChild(el("span", "chev", "›"));
  r.onclick = onclick;
  return r;
}

// ---------- People ----------
LOADERS.people = () => { refreshReach(); return withFiles([FILES.brief, FILES.contacted, FILES.drafts], paintPeople); };

let peopleFocus = null; // a name Merl tapped under "Up next"
function paintPeople(offline) {
  const root = $("tab-people");
  root.replaceChildren();
  const b = brief();
  const d = today();
  const contacted = text(FILES.contacted);
  const picks = b ? b.picks : [];
  const open = picks.filter((p) => !contactFor(contacted, d, p.name));
  const handled = picks.filter((p) => contactFor(contacted, d, p.name));
  header(root, "Outreach", "People", picks.length ? `${handled.length} of ${picks.length} handled today. One at a time.` : "The morning run picks five people a day.");
  offlineNote(root, offline);
  const note = briefNote(b);
  if (note) root.appendChild(el("p", "muted small", note));

  // One person. Sent or Skip brings the next.
  const focus = open.find((p) => p.name === peopleFocus) || open[0];
  if (focus) {
    h2(root, "Now", `${picks.indexOf(focus) + 1} of ${picks.length}`);
    root.appendChild(personCard(focus, null, true));
  } else if (picks.length) {
    const card = el("div", "card mint");
    card.appendChild(el("p", "person-why", `All ${picks.length} handled today. Nice.`));
    root.appendChild(card);
  }
  const rest = open.filter((p) => p !== focus);
  if (rest.length) {
    h2(root, "Up next", String(rest.length));
    const list = el("div");
    for (const p of rest) {
      list.appendChild(planRow(initials(p.name), p.name, p.summary.length > 80 ? p.summary.slice(0, 79).trimEnd() + "…" : p.summary, () => { peopleFocus = p.name; paintPeople(offline); }));
    }
    root.appendChild(list);
  }
  if (handled.length) {
    h2(root, "Handled today", String(handled.length));
    for (const p of handled) {
      const c = contactFor(contacted, d, p.name);
      root.appendChild(el("div", "log-line", `${c.skipped ? "Skipped" : "Sent"} ${c.time} · ${p.name}`));
    }
  }

  const others = parseContacted(contacted, d).filter((c) => !picks.some((p) => p.name.toLowerCase() === c.name.toLowerCase()));
  if (others.length) {
    h2(root, "Also reached today");
    for (const c of others) root.appendChild(el("div", "log-line", `${c.time} ${c.name}, ${c.note}`));
  }
  const links = el("div", "link-row");
  links.appendChild(gmailAppLink());
  root.appendChild(links);
  root.appendChild(el("p", "muted small", "Open draft goes straight to that draft in Gmail. Copy puts the words on your clipboard for a text or LinkedIn. The Gmail app opens on your inbox, where the five are starred."));

  paintReach(root, picks, contacted, d, offline);
}

// Everyone else Merl owes a reply, and the people who owe him one, from the
// thread ledger. The ledger is large, so the phone keeps only this parsed
// copy, never the raw file.
function loadReach() {
  try { return JSON.parse(localStorage.getItem(REACH_KEY)) || null; } catch { return null; }
}
let reachRequest = null;
function refreshReach() {
  if (reachRequest) return;
  reachRequest = gh.getFile(THREADS)
    .then((f) => {
      const t = parseThreads(f.content);
      localStorage.setItem(REACH_KEY, JSON.stringify({ at: Date.now(), ...t }));
      if (activeTab() === "people") paintPeople(false);
    })
    .catch(() => {})
    .finally(() => { reachRequest = null; });
}
let reachShowAll = false;
function paintReach(root, picks, contacted, d, offline) {
  const reach = loadReach();
  if (!reach) {
    h2(root, "Everyone else");
    root.appendChild(el("p", "muted", "Loading the thread ledger…"));
    return;
  }
  const handled = [...picks.map((p) => p.name), ...parseContacted(contacted, d).map((c) => c.name)];
  const owe = reachList(reach.owe, handled);
  const shown = reachShowAll ? owe : owe.slice(0, 10);
  const real = owe.filter((x) => !x.low).length;
  h2(root, "Everyone else", `${real} real asks · ${owe.length - real} low signal`);
  root.appendChild(el("p", "muted small", "Real asks first, freshest first. Forwards and mass sends sit at the end."));
  const list = el("div");
  for (const x of shown) list.appendChild(reachRow(x, offline));
  root.appendChild(list);
  if (owe.length > shown.length) {
    root.appendChild(btn(`Show all ${owe.length}`, "text-link", () => { reachShowAll = true; paintPeople(offline); }));
  }

  const owed = reachList(reach.owed, handled);
  if (owed.length) {
    const det = el("details", "card");
    det.style.marginTop = "18px";
    det.appendChild(el("summary", "", `Waiting on them · ${owed.length}`));
    det.appendChild(el("p", "muted small", "They owe you a reply. A short nudge counts as reaching out."));
    for (const x of owed.slice(0, 40)) det.appendChild(reachRow(x, offline));
    root.appendChild(det);
  }
  const age = Math.round((Date.now() - reach.at) / 60000);
  root.appendChild(el("p", "muted small", `From the thread ledger${age > 60 ? `, read ${Math.round(age / 60)} h ago` : ""}.`));
}
function reachRow(x, offline) {
  const row = el("div", "task");
  const body = el("div", "task-body");
  const top = el("div", "ex-top");
  top.appendChild(el("span", "person-name", x.name));
  if (x.days !== null) top.appendChild(el("span", "ex-scheme", x.days === 0 ? "today" : `${x.days} d`));
  body.appendChild(top);
  if (x.org) body.appendChild(el("div", "muted small", x.org));
  body.appendChild(el("div", "ex-desc", x.what.length > 160 ? x.what.slice(0, 157) + "…" : x.what));
  const acts = el("div", "actions");
  if (x.link) {
    acts.appendChild(iconLink("mail", /msg-a:/.test(x.link) ? "Open draft" : "Open thread", x.link));
  }
  acts.appendChild(iconBtn("check", "Sent", "btn dark", (b) => {
    if (offline) { setStatus("Offline. Try again when the network is back.", "err"); return; }
    b.disabled = true;
    markContact({ name: x.name }, "sent, tapped Sent in the app", `${x.name.split(" ")[0]} is done. Nice.`);
  }));
  body.appendChild(acts);
  row.appendChild(body);
  return row;
}

// ---------- Tasks ----------
LOADERS.tasks = () => withFiles([FILES.tasks], paintTasks);

function paintTasks(offline) {
  const root = $("tab-tasks");
  root.replaceChildren();
  const md = text(FILES.tasks);
  const open = openTasks(md);
  const due = dueTasks(md);
  const parked = parkedTasks(md);
  header(root, "To-do", "Tasks", `${due.length} due or overdue · ${open.length} open · ${parked.length} parked`);
  offlineNote(root, offline);

  const seg = el("div", "seg");
  for (const [key, label] of [["due", "Due now"], ["all", "All tasks"], ["parked", "Parked"]]) {
    seg.appendChild(btn(label, taskView === key ? "on" : "", () => { taskView = key; paintTasks(offline); }));
  }
  root.appendChild(seg);

  if (taskView === "due") {
    if (!due.length) root.appendChild(el("p", "muted", "Nothing due or overdue. Open All tasks to pick the next one."));
    const list = el("div");
    list.style.marginTop = "10px";
    for (const t of due) list.appendChild(taskRow(t, offline));
    root.appendChild(list);
    return;
  }
  const d = today();
  if (taskView === "parked") {
    root.appendChild(el("p", "muted", "Parked by rule: no date for 30 days, or more than 14 days overdue. Nothing here needs you. Bring one back only when it is live again; it comes back due in 3 days."));
    const list = el("div");
    list.style.marginTop = "10px";
    for (const t of parked) {
      const det = el("details", "parked");
      det.appendChild(el("summary", "", taskTitle(t.text)));
      det.appendChild(richText("draft-body", t.text));
      det.appendChild(el("div", "muted small", `${t.parkedOn ? `Parked ${t.parkedOn}` : "Parked earlier"} · from ${t.from}${t.due ? ` · was due ${t.due}` : ""}`));
      const row = el("div", "actions");
      row.appendChild(btn("Bring back", "btn dark", (b) => {
        if (offline) { setStatus("Offline. Try again when the network is back.", "err"); return; }
        taskWrite(b, (c) => bringBack(c, t.line, d), `task: bring back "${t.text.slice(0, 50)}"`, "Back on the list, due in 3 days");
      }));
      det.appendChild(row);
      list.appendChild(det);
    }
    root.appendChild(list);
    return;
  }
  for (const name of SECTIONS) {
    const tasks = open.filter((t) => t.section === name).sort((a, b) => {
      const p = PRI_ORDER[effectivePriority(a, d)] - PRI_ORDER[effectivePriority(b, d)];
      return p || ((a.due || "9999") < (b.due || "9999") ? -1 : 1);
    });
    root.appendChild(el("div", "section-h", `${name} · ${tasks.length}`));
    if (!tasks.length) root.appendChild(el("p", "muted", "Nothing here."));
    const list = el("div");
    for (const t of tasks) list.appendChild(taskRow(t, offline));
    root.appendChild(list);
  }
}

function openTaskSheet(task) {
  sheetCtx = task ? { mode: "edit", line: task.line } : { mode: "add" };
  $("sheetTitle").textContent = task ? "Edit task" : "New task";
  $("tText").value = task ? task.text : "";
  $("tSection").value = task ? task.section : "Business";
  $("tPriority").value = task ? task.priority : "Low";
  $("tDue").value = task && task.due ? task.due : "";
  $("sheetErr").textContent = "";
  $("tDelete").classList.toggle("hidden", !task);
  $("taskSheet").classList.remove("hidden");
}
$("fab").onclick = () => openTaskSheet(null);
$("tCancel").onclick = () => $("taskSheet").classList.add("hidden");
$("tDelete").onclick = async () => {
  if (sheetCtx.mode !== "edit" || !confirm("Delete this task? It stays in git history.")) return;
  $("tDelete").disabled = true;
  try {
    await write(FILES.tasks, (c) => deleteTask(c, sheetCtx.line), "task: delete");
    $("taskSheet").classList.add("hidden");
    setStatus("Deleted", "ok");
    LOADERS[activeTab()]();
  } catch (e) {
    $("sheetErr").textContent = e.message;
  } finally {
    $("tDelete").disabled = false;
  }
};
$("tSave").onclick = async () => {
  const t = $("tText").value.trim();
  if (!t) { $("sheetErr").textContent = "Type the task first"; return; }
  const fields = { section: $("tSection").value, priority: $("tPriority").value, due: $("tDue").value || null, text: t };
  $("tSave").disabled = true;
  try {
    if (sheetCtx.mode === "edit") {
      await write(FILES.tasks, (c) => updateTask(c, sheetCtx.line, fields), `task: edit "${t.slice(0, 50)}"`);
    } else {
      await write(FILES.tasks, (c) => addTask(c, { ...fields, added: today(), source: "capture-pwa" }), `task: add "${t.slice(0, 50)}"`);
    }
    $("taskSheet").classList.add("hidden");
    setStatus("Saved", "ok");
    LOADERS[activeTab()]();
  } catch (e) {
    $("sheetErr").textContent = e.message;
  } finally {
    $("tSave").disabled = false;
  }
};

// ---------- Food ----------
const food = createFoodTab({ el, btn, header, h2, offlineNote, setStatus, text, write, today, root: $("tab-food"), $, files: FILES });
LOADERS.food = () => withFiles(FOOD_FILES, food.paint);

// ---------- Workout ----------
LOADERS.workout = () => withFiles([FILES.todayWorkout, FILES.ledger, FILES.program, FILES.brief], paintWorkout);

function getWorkoutState(day) {
  try {
    const s = JSON.parse(localStorage.getItem(LS.workout));
    if (s && s.day === day && s.date === today()) return s;
  } catch {}
  return { day, date: today(), checked: {}, loads: {}, started: null, fields: {} };
}
function putWorkoutState(s) { localStorage.setItem(LS.workout, JSON.stringify(s)); }

function paintWorkout(offline) {
  const root = $("tab-workout");
  root.replaceChildren();
  const tw = text(FILES.todayWorkout);
  const { activeDay, card } = extractPhoneCard(tw);
  const wo = workoutInfo();
  const label = dayLabel(activeDay);
  header(root, "Training", "Workout", `${label.replace(":", " ·")} · about 45 min · week ${wo.week} of 3`);
  offlineNote(root, offline);

  if (wo.loggedToday) {
    const done = el("div", "card mint");
    done.appendChild(el("div", "person-name", "Logged today"));
    done.appendChild(el("p", "person-why", `That is ${wo.week} of 3 this week${wo.week >= 3 ? ". Session 4 is the ideal week." : "."}`));
    root.appendChild(done);
  }
  if (!card) {
    root.appendChild(el("div", "card", "No workout card yet. Ask: \"prep my workout card\"."));
  } else {
    paintWorkoutCard(root, activeDay, label, card, wo.loggedToday);
  }

  h2(root, "This week", `${wo.week} of 3 done`);
  const week = weekAhead({ ledgerMd: text(FILES.ledger), programMd: text(FILES.program), today: today() });
  for (const w of week) {
    const row = el("div", `week-row ${w.status}`);
    const dt = new Date(w.date + "T12:00:00");
    row.appendChild(el("span", "week-date", dt.toLocaleDateString("en-US", { weekday: "short", month: "numeric", day: "numeric" })));
    row.appendChild(el("span", "week-name", `Day ${w.day}: ${w.name}`));
    row.appendChild(el("span", "tag" + (w.status === "done" ? " sent" : ""), w.status === "done" ? "done" : w.status));
    root.appendChild(row);
  }
  root.appendChild(el("p", "muted small", "Planned dates are suggestions. A session that counts is the full one, about 45 minutes."));
}

function paintWorkoutCard(root, activeDay, label, card, loggedToday) {
  const state = getWorkoutState(activeDay);
  const { introduction, items, options } = parseWorkoutPlan(card);
  const repaint = () => paintWorkout(false);

  const head = el("div", "card mint");
  const top = el("div", "wo-head");
  top.appendChild(el("b", "", label.replace(":", " ·")));
  top.appendChild(el("span", "tag", loggedToday ? "Logged" : state.started ? `Started ${state.started}` : "Planned"));
  head.appendChild(top);
  const checked = items.filter((i) => state.checked[i.text]).length;
  head.appendChild(el("p", "muted small", `${checked} of ${items.length} done. Tick each move as you finish it.`));
  if (!state.started && !loggedToday) {
    const row = el("div", "actions");
    row.appendChild(btn("Start session", "btn dark", () => {
      state.started = clockNow();
      state.startedAt = Date.now();
      putWorkoutState(state);
      repaint();
    }));
    head.appendChild(row);
  }
  root.appendChild(head);

  if (introduction) {
    const det = el("details", "card");
    det.appendChild(el("summary", "", "Before you start: hip, effort, and sleep notes"));
    det.appendChild(el("div", "pre", introduction.replace(/^WORKOUT\s*/i, "")));
    root.appendChild(det);
  }

  // One card per block, with a tick box, the plan, and a short description
  // under each move. The load chip shows the planned load; tap it to change.
  let group = null;
  let box = null;
  for (const it of items) {
    if (it.group !== group || !box) {
      group = it.group;
      box = el("div", "card");
      box.appendChild(el("div", "wo-group", (group || "Plan").replace(/:$/, "")));
      root.appendChild(box);
    }
    const ex = parseExercise(it.text);
    const on = Boolean(state.checked[it.text]);
    const row = el("div", "ex" + (on ? " done" : ""));
    const tick = el("button", "box" + (on ? " on" : ""));
    tick.setAttribute("aria-label", (on ? "Untick " : "Tick ") + ex.name);
    tick.onclick = () => { state.checked[it.text] = !on; putWorkoutState(state); repaint(); };
    row.appendChild(tick);
    const main = el("div", "ex-main");
    const line = el("div", "ex-top");
    line.appendChild(el("span", "ex-name", ex.name));
    if (ex.scheme) line.appendChild(el("span", "ex-scheme", ex.scheme));
    main.appendChild(line);
    if (ex.description) main.appendChild(el("div", "ex-desc", ex.description));
    const load = state.loads[it.text] ?? ex.load;
    if (load) {
      const chip = el("button", "load" + (state.loads[it.text] !== undefined ? " set" : ""), load);
      chip.onclick = () => {
        const v = prompt(`Load for ${ex.name}`, load || "");
        if (v === null) return;
        state.loads[it.text] = v.trim();
        putWorkoutState(state);
        repaint();
      };
      main.appendChild(chip);
    }
    row.appendChild(main);
    box.appendChild(row);
  }

  if (options) {
    const det = el("details", "card");
    det.appendChild(el("summary", "", "Swaps and options"));
    det.appendChild(el("div", "pre", options));
    root.appendChild(det);
  }

  if (loggedToday) return;
  const log = el("div", "card");
  log.appendChild(el("div", "wo-group", "Log the session"));
  const field = (key, label, kind = "input") => {
    const f = el("div", "field");
    f.appendChild(el("label", "", label));
    const inp = el(kind);
    if (kind === "input") inp.inputMode = "numeric";
    inp.value = state.fields[key] || "";
    inp.oninput = () => { state.fields[key] = inp.value; putWorkoutState(state); };
    f.appendChild(inp);
    return f;
  };
  log.appendChild(field("notes", "Notes (optional)", "textarea"));
  const more = el("details");
  more.appendChild(el("summary", "muted small", "Readiness and hip (optional)"));
  const r3 = el("div", "row3");
  r3.append(field("readiness", "Readiness %"), field("hipBefore", "Hip before /10"), field("hipAfter", "Hip after /10"));
  more.appendChild(r3);
  log.appendChild(more);
  const done = btn("Done, log the session", "btn dark wide", async (b) => {
    const rows = items.map((it) => {
      const ex = parseExercise(it.text);
      return { name: ex.name, scheme: ex.scheme, load: state.loads[it.text] ?? ex.load, done: Boolean(state.checked[it.text]) };
    });
    if (!rows.some((r) => r.done) && !(state.fields.notes || "").trim()) {
      setStatus("Tick what you did, or add a note first", "err");
      return;
    }
    const f = state.fields;
    const notes = [
      f.readiness && `Readiness ${f.readiness}%.`,
      (f.hipBefore || f.hipAfter) && `Hip before ${f.hipBefore || "?"}/10, after ${f.hipAfter || "?"}/10.`,
      f.notes,
    ].filter(Boolean).join(" ");
    const finished = clockNow();
    const minutes = state.startedAt ? Math.round((Date.now() - state.startedAt) / 60000) : null;
    const date = today();
    const entry = buildLedgerEntry({ date, label, started: state.started, finished, minutes, rows, notes });
    b.disabled = true;
    try {
      await write(FILES.ledger, (md) => upsertLedgerEntry(md, entry, date), `workout: ${date} ${label}`);
      localStorage.removeItem(LS.workout);
      setStatus("Logged in the ledger. That one counts.", "ok");
      repaint();
    } catch (e) {
      b.disabled = false;
      setStatus(e.message, "err");
    }
  });
  log.appendChild(done);
  root.appendChild(log);
}

// ---------- Score ----------
LOADERS.score = () => withFiles([FILES.board, FILES.score, FILES.contacted, FILES.ledger, FILES.money], paintScore);

function paintScore(offline) {
  const root = $("tab-score");
  root.replaceChildren();
  const d = today();
  const s = weekScore({ scoreMd: text(FILES.score), contactedMd: text(FILES.contacted), ledgerMd: text(FILES.ledger), moneyMd: text(FILES.money), today: d });
  const monthName = new Intl.DateTimeFormat("en-US", { timeZone: "America/Phoenix", month: "long" }).format(new Date());
  header(root, "The score", "This week", "You and Sara, what to do next, then your three numbers.");
  offlineNote(root, offline);

  const board = parseBoard(text(FILES.board));
  root.appendChild(scoreBoardCard(board, d));
  const next = nextMovesCard(el, board, d);
  if (next) {
    h2(root, "What to do next", "points it adds");
    root.appendChild(next);
  }
  h2(root, "Your three numbers");

  const big = (label, n, shown, of, ofLabel) => {
    const c = el("div", "card");
    c.appendChild(el("div", "eyebrow", label));
    const row = el("div", "big-num");
    row.appendChild(el("span", "n", shown));
    row.appendChild(el("span", "of", ofLabel));
    c.appendChild(row);
    const bar = el("div", "bar");
    const fill = el("i");
    fill.style.width = pct(n, of) + "%";
    bar.appendChild(fill);
    c.appendChild(bar);
    return c;
  };
  root.appendChild(big("People reached", s.peopleWeek, String(s.peopleWeek), TARGETS.peopleWeek, "of 25 this week"));
  root.appendChild(big("Full workouts", s.workoutsWeek, String(s.workoutsWeek), TARGETS.workoutsWeek, "of 3, ideal 4"));
  root.appendChild(big(`Money in, ${monthName}`, s.moneyMonth, money$(s.moneyMonth), TARGETS.moneyMonth, "of $4,000"));

  h2(root, "Money moves", monthName);
  const row = el("div", "actions");
  row.appendChild(btn("Log money", "btn dark", () => openMoneySheet()));
  root.appendChild(row);
  const actions = s.moneyActions.slice().reverse();
  if (!actions.length) root.appendChild(el("p", "muted", "Nothing logged this month. A proposal sent counts as a move."));
  for (const m of actions.slice(0, 12)) root.appendChild(el("div", "log-line", `${m.day.slice(5)} · ${m.text}`));

  if (s.days.length) {
    h2(root, "Days this week");
    for (const day of s.days) {
      root.appendChild(el("div", "log-line", `${day.day.slice(5)} · people ${day.sent}/${day.total} · workout ${day.workout} · money ${day.money}`));
    }
  }
  const links = el("div", "link-row");
  links.appendChild(btn("Reconnect this phone", "text-link", () => showConnect("")));
  root.appendChild(links);
}

let moneyKind = "payment";
function openMoneySheet() {
  $("mAmount").value = "";
  $("mNote").value = "";
  $("moneyErr").textContent = "";
  $("moneySheet").classList.remove("hidden");
}
for (const b of $("moneyKinds").querySelectorAll("button")) {
  b.onclick = () => {
    moneyKind = b.dataset.kind;
    for (const x of $("moneyKinds").querySelectorAll("button")) x.classList.toggle("on", x === b);
  };
}
$("mCancel").onclick = () => $("moneySheet").classList.add("hidden");
$("mSave").onclick = async () => {
  const note = $("mNote").value.trim();
  const amount = $("mAmount").value.trim();
  if (!note && !amount) { $("moneyErr").textContent = "Add an amount or who it is for"; return; }
  $("mSave").disabled = true;
  try {
    const line = moneyLine({ kind: moneyKind, amount, note });
    await write(FILES.money, (md) => appendMoney(md, line), `money: ${moneyKind}`);
    $("moneySheet").classList.add("hidden");
    setStatus("Logged. Newton approves.", "ok");
    LOADERS[activeTab()]();
  } catch (e) {
    $("moneyErr").textContent = e.message;
  } finally {
    $("mSave").disabled = false;
  }
};

// ---------- Note (free, offline-safe capture) ----------
function paintQueue(q) {
  $("pending").innerHTML = "";
  if (!q.length) return;
  $("pending").append(`${q.length} unsent note${q.length > 1 ? "s" : ""} `);
  $("pending").appendChild(btn("retry", "", flushQueue));
}
const notePath = (dest) => (dest === "workout" ? FILES.workoutCapture : FILES.inbox);
// The queue rules (ids, what leaves after an upload, one flush at a time) live
// in note-queue.js. This wires them to localStorage, the badge, and GitHub.
const queue = createNoteQueue({
  load() {
    try { return JSON.parse(localStorage.getItem(LS.queue)) || []; } catch { return []; }
  },
  save(q) {
    localStorage.setItem(LS.queue, JSON.stringify(q));
    paintQueue(q);
  },
  send(dest, mine) {
    const entries = mine.map((i) => buildEntry(i.text, new Date(i.ts || Date.now())));
    return write(notePath(dest), (c) => insertAllUnderUnprocessed(c, entries), `capture: ${mine.length} queued ${dest} note${mine.length > 1 ? "s" : ""} from phone`);
  },
  newId: () => (globalThis.crypto?.randomUUID ? crypto.randomUUID() : `${Date.now()}-${Math.random().toString(36).slice(2)}`),
});
async function flushQueue() {
  if (!ready) return;
  const { sent, error } = await queue.flush();
  if (sent) setStatus(`Sent ${sent} queued note${sent > 1 ? "s" : ""}`, "ok");
  if (error) setStatus(`Queue send failed (${error.message})`, "err");
}
$("noteBtn").onclick = async () => {
  const t = $("askInput").value.trim();
  if (!t || !ready) return;
  const dest = activeTab() === "workout" ? "workout" : "inbox";
  $("noteBtn").disabled = true;
  try {
    await write(notePath(dest), (c) => insertUnderUnprocessed(c, buildEntry(t, new Date())), `capture: ${dest} note from phone`);
    $("askInput").value = "";
    setStatus(dest === "workout" ? "Saved to the workout log" : "Saved to the inbox. The morning run files it.", "ok");
    flushQueue();
  } catch (e) {
    queue.add({ dest, text: t, ts: Date.now() });
    $("askInput").value = "";
    setStatus(`Offline (${e.message}). Saved on this phone.`, "err");
  } finally {
    $("noteBtn").disabled = false;
  }
};

// ---------- Ask (the agent: for what no button holds) ----------
let askHistory = [];
function askBubble(cls, t) {
  $("askPanel").classList.remove("hidden");
  const div = el("div", "ask-msg " + cls, t);
  $("askLog").appendChild(div);
  div.scrollIntoView({ block: "end" });
  return div;
}
$("askClear").onclick = () => {
  $("askLog").replaceChildren();
  askHistory = [];
  $("askPanel").classList.add("hidden");
};
function applyAgentWrite(w) {
  if (!w || !w.path) return;
  noteWritten(w.path, w.content);
  markChanged(tabForPath(w.path));
}
$("askSend").onclick = async () => {
  const message = $("askInput").value.trim();
  if (!message || !ready) return;
  $("askInput").value = "";
  $("askSend").disabled = true;
  askBubble("user", message);
  const bubble = askBubble("agent pending", "Working…");
  const step = el("div", "ask-step", "");
  bubble.appendChild(step);
  let reply = "";
  const paint = () => { bubble.textContent = reply; bubble.appendChild(step); bubble.scrollIntoView({ block: "end" }); };
  try {
    const res = await streamAgent(
      { apiBase: API_BASE, token, history: askHistory, message },
      {
        onText: (t) => { bubble.classList.remove("pending"); reply += t; paint(); },
        onStep: (s) => { step.textContent = s; },
        onWritten: applyAgentWrite,
      },
    );
    bubble.classList.remove("pending");
    if (!reply) { reply = res.reply; paint(); }
    step.remove();
    for (const w of res.written) applyAgentWrite(w);
    if (res.written.length) bubble.appendChild(el("div", "ask-files", "updated: " + res.written.map((w) => w.path).join(", ")));
    askHistory = [...askHistory, { role: "user", content: message }, { role: "assistant", content: res.reply }].slice(-10);
  } catch (e) {
    bubble.remove();
    askBubble("err", e.message);
    noteAuthFailure(e);
  } finally {
    $("askSend").disabled = false;
  }
};
$("askInput").addEventListener("keydown", (e) => {
  if (e.key === "Enter" && !e.shiftKey) { e.preventDefault(); $("askSend").onclick(); }
});

// ---------- install prompt ----------
let installEvent = null;
window.addEventListener("beforeinstallprompt", (e) => { e.preventDefault(); installEvent = e; $("installBtn").classList.remove("hidden"); });
$("installBtn").onclick = async () => {
  if (!installEvent) return;
  installEvent.prompt();
  if ((await installEvent.userChoice).outcome === "accepted") $("installBtn").classList.add("hidden");
  installEvent = null;
};
window.addEventListener("appinstalled", () => $("installBtn").classList.add("hidden"));

// ---------- connect ----------
function makeClient() {
  gh = new GitHubClient({ ...REPO, apiBase: API_BASE, token });
}
function showConnect(msg) {
  $("tokenInput").value = "";
  $("connectErr").textContent = msg || "";
  $("connectSheet").classList.remove("hidden");
  setTimeout(() => $("tokenInput").focus(), 50);
}
let authPrompted = false;
function noteAuthFailure(e) {
  if (authPrompted || !/\(401\)|bad app token|unauthor/i.test(e.message || "")) return;
  authPrompted = true;
  showConnect("The server did not accept this phone's token. Type it again.");
}
$("connectCancel").onclick = () => $("connectSheet").classList.add("hidden");
$("connectSave").onclick = async () => {
  const t = $("tokenInput").value.trim();
  if (!t) { $("connectErr").textContent = "Type the app token"; return; }
  $("connectSave").disabled = true;
  try {
    const probe = new GitHubClient({ ...REPO, apiBase: API_BASE, token: t });
    await probe.getFile(FILES.brief);
    localStorage.setItem(LS.token, t);
    forgetOldKeys();
    token = t;
    authPrompted = false;
    $("connectSheet").classList.add("hidden");
    start();
    setStatus("Connected", "ok");
  } catch (e) {
    $("connectErr").textContent = /\(401\)/.test(e.message) ? "The server did not accept that token." : e.message;
  } finally {
    $("connectSave").disabled = false;
  }
};
$("tokenInput").addEventListener("keydown", (e) => { if (e.key === "Enter") $("connectSave").click(); });

// ---------- keeping the view live ----------
// The app stays open for days while the routines and the bot edit the repo.
// Refetch when it comes back to the front, throttled.
const AUTO_REFRESH_MS = 20000;
let lastRefresh = 0;
function autoRefresh() {
  if (!ready || document.visibilityState !== "visible") return;
  if (Date.now() - lastRefresh < AUTO_REFRESH_MS) return;
  refreshActive();
}
document.addEventListener("visibilitychange", autoRefresh);
window.addEventListener("focus", autoRefresh);
window.addEventListener("online", () => { flushQueue(); autoRefresh(); });
$("refreshBtn").onclick = refreshActive;

// ---------- boot ----------
function start() {
  ready = true;
  makeClient();
  flushQueue();
  showTab(location.hash.slice(1) || "today", { push: false });
}
async function boot() {
  paintQueue(queue.items());
  token = loadToken();
  if (token) { start(); return; }
  // A Google session cookie also works when the server has sign-in on.
  if (await signedIn(API_BASE)) { start(); return; }
  showTab(location.hash.slice(1) || "today", { push: false });
  showConnect("");
}
boot();
if ("serviceWorker" in navigator) navigator.serviceWorker.register("sw.js");
