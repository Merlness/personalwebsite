// Parser, serializer, and operations for the Life Organizer tasks.md.
// Format (SOP section 2):
//   - [ ] {Priority} | Due: {YYYY-MM-DD or none} | {Description} | Added: {YYYY-MM-DD} | Source: {source}
// Pending Review items:
//   - [ ] [REVIEW] | Source: {source} | Raw: {raw} | Added: {YYYY-MM-DD}
// Archived tasks carry a trailing "| Done: {YYYY-MM-DD}".

const TASK_RE = /^- \[( |x)\] (High|Medium|Low) \| Due: (\S+) \| (.+?) \| Added: (\d{4}-\d{2}-\d{2}) \| Source: (.+?)(?: \| Done: (\d{4}-\d{2}-\d{2}))?$/;
const REVIEW_RE = /^- \[ \] \[REVIEW\] \| Source: (.+?) \| Raw: (.+?) \| Added: (\d{4}-\d{2}-\d{2})$/;
const PLACEHOLDER_RE = /^_No active tasks yet\._$/;

export function parseTasks(md) {
  const lines = md.split("\n");
  const model = { preamble: [], sections: [] };
  let section = null;
  let inComment = false;
  for (const line of lines) {
    const wasInComment = inComment || line.trimStart().startsWith("<!--");
    if (line.trimStart().startsWith("<!--") && !line.includes("-->")) inComment = true;
    if (inComment && line.includes("-->")) inComment = false;
    if (wasInComment) {
      (section ? section.lines : model.preamble).push(line);
      continue;
    }
    const heading = line.match(/^## (.+)$/);
    if (heading) {
      section = { name: heading[1], lines: [], tasks: [], reviews: [] };
      model.sections.push(section);
      continue;
    }
    if (!section) {
      model.preamble.push(line);
      continue;
    }
    section.lines.push(line);
    const t = line.match(TASK_RE);
    if (t) {
      section.tasks.push({
        done: t[1] === "x",
        priority: t[2],
        due: t[3] === "none" ? null : t[3],
        text: t[4],
        added: t[5],
        source: t[6],
        ...(t[7] ? { doneDate: t[7] } : {}),
        line,
        section: section.name,
      });
      continue;
    }
    const r = line.match(REVIEW_RE);
    if (r) section.reviews.push({ source: r[1], raw: r[2], added: r[3], line, section: section.name });
  }
  return model;
}

export function serializeTasks(model) {
  const parts = [...model.preamble];
  for (const s of model.sections) parts.push(`## ${s.name}`, ...s.lines);
  return parts.join("\n");
}

export function taskToLine(t) {
  const box = t.done ? "x" : " ";
  const base = `- [${box}] ${t.priority} | Due: ${t.due || "none"} | ${t.text} | Added: ${t.added} | Source: ${t.source}`;
  return t.doneDate ? `${base} | Done: ${t.doneDate}` : base;
}

function findSection(model, name) {
  const s = model.sections.find((x) => x.name === name);
  if (!s) throw new Error(`section not found: ${name}`);
  return s;
}

// Insert a task line at the end of a section's task block. Replaces the
// "_No active tasks yet._" placeholder when it is the only content.
function insertTaskLine(section, line) {
  const placeholderIdx = section.lines.findIndex((l) => PLACEHOLDER_RE.test(l.trim()));
  if (placeholderIdx !== -1 && section.tasks.length === 0) {
    section.lines[placeholderIdx] = line;
    return;
  }
  let last = -1;
  for (let i = 0; i < section.lines.length; i++) {
    if (TASK_RE.test(section.lines[i])) last = i;
  }
  if (last !== -1) section.lines.splice(last + 1, 0, line);
  else {
    // empty section: insert after leading blank line, keeping one blank before
    let i = 0;
    while (i < section.lines.length && section.lines[i].trim() === "") i++;
    section.lines.splice(i, 0, line, "");
  }
}

export function addTask(md, { section, priority, due, text, added, source }) {
  const model = parseTasks(md);
  const s = findSection(model, section);
  insertTaskLine(s, taskToLine({ done: false, priority, due, text, added, source }));
  return serializeTasks(model);
}

function removeLine(model, line) {
  for (const s of model.sections) {
    const i = s.lines.indexOf(line);
    if (i !== -1) {
      s.lines.splice(i, 1);
      // drop a doubled blank left behind
      if (s.lines[i] === "" && (i === 0 || s.lines[i - 1] === "")) s.lines.splice(i, 1);
      return s;
    }
  }
  throw new Error("task not found, the list may have changed: " + line);
}

export function completeTask(md, line, today) {
  const m = line.match(TASK_RE);
  if (!m) throw new Error("not a task line: " + line);
  const model = parseTasks(md);
  removeLine(model, line);
  const archive = findSection(model, "Archive");
  const parsed = parseTasks(`## X\n${line}`).sections[0].tasks[0];
  const doneLine = taskToLine({ ...parsed, done: true, doneDate: today });
  // append after the last archived task, or after the italic note; lines
  // inside HTML comments (the format example) must never anchor insertion
  let at = -1, inComment = false;
  for (let i = 0; i < archive.lines.length; i++) {
    const line = archive.lines[i];
    if (line.trimStart().startsWith("<!--")) inComment = true;
    if (inComment) { if (line.includes("-->")) inComment = false; continue; }
    if (TASK_RE.test(line)) at = i;
    else if (at === -1 && line.trim().startsWith("_")) at = i;
  }
  archive.lines.splice(at + 1, 0, "", doneLine);
  const out = serializeTasks(model).replace(/\n{3,}/g, "\n\n");
  return out;
}

export function updateTask(md, line, changes) {
  const model = parseTasks(md);
  const owner = model.sections.find((s) => s.lines.includes(line));
  if (!owner) throw new Error("task not found, the list may have changed: " + line);
  const parsed = parseTasks(`## X\n${line}`).sections[0].tasks[0];
  const updated = { ...parsed, ...changes };
  if (!changes.section || changes.section === owner.name) {
    owner.lines[owner.lines.indexOf(line)] = taskToLine(updated); // in place, keep position
    return serializeTasks(model);
  }
  removeLine(model, line);
  insertTaskLine(findSection(model, changes.section), taskToLine(updated));
  return serializeTasks(model).replace(/\n{3,}/g, "\n\n");
}

export function deleteTask(md, line) {
  const model = parseTasks(md);
  removeLine(model, line);
  return serializeTasks(model).replace(/\n{3,}/g, "\n\n");
}

// ---------- Parked ----------
// life-organizer/tools/park.mjs moves stale tasks under "## Parked" and adds
// " | Parked: YYYY-MM-DD from <Section>" to the line. That script owns the
// marker format; this is the phone's copy of it.
export const PARKED_RE = / \| Parked: (\d{4}-\d{2}-\d{2}) from ([A-Za-z ]+?)\s*$/;

function addDays(iso, n) {
  return new Date(Date.parse(iso) + n * 86400000).toISOString().slice(0, 10);
}

// Open tasks under "## Parked", newest park first, with the marker split off.
export function parkedTasks(md) {
  const s = parseTasks(md).sections.find((x) => x.name === "Parked");
  if (!s) return [];
  return s.tasks.filter((t) => !t.done).map((t) => {
    const m = t.line.match(PARKED_RE);
    return { ...t, source: t.source.replace(PARKED_RE, ""), parkedOn: m ? m[1] : null, from: m ? m[2] : "Business" };
  }).sort((a, b) => (a.parkedOn || "") < (b.parkedOn || "") ? 1 : (a.parkedOn || "") > (b.parkedOn || "") ? -1 : 0);
}

function sectionBefore(model, name, before, intro) {
  let s = model.sections.find((x) => x.name === name);
  if (s) return s;
  s = { name, lines: ["", intro, ""], tasks: [], reviews: [] };
  const at = model.sections.findIndex((x) => x.name === before);
  model.sections.splice(at === -1 ? model.sections.length : at, 0, s);
  return s;
}

// Bring a parked task back to the section it came from. A task with no date,
// or a date in the past, would park again on the next run, so coming back
// means a date: three days from today.
export function bringBack(md, line, today) {
  const parsed = parseTasks(`## X\n${line}`).sections[0].tasks[0];
  if (!parsed) throw new Error("not a task line: " + line);
  const m = line.match(PARKED_RE);
  const model = parseTasks(md);
  removeLine(model, line);
  const dest = model.sections.find((s) => s.name === (m ? m[2] : "Business")) || findSection(model, "Business");
  const due = parsed.due && parsed.due >= today ? parsed.due : addDays(today, 3);
  insertTaskLine(dest, taskToLine({ ...parsed, due, source: parsed.source.replace(PARKED_RE, "") }));
  return serializeTasks(model).replace(/\n{3,}/g, "\n\n");
}

// Drop a task for good without deleting it: it moves under "## Dropped".
export function dropTask(md, line, today) {
  const model = parseTasks(md);
  removeLine(model, line);
  const dest = sectionBefore(model, "Dropped", "Archive", "Dropped by Merl. Kept as a record; nothing reads this section.");
  let last = dest.lines.length - 1;
  while (last >= 0 && dest.lines[last].trim() === "") last--;
  dest.lines.splice(last + 1, 0, `${line.replace(PARKED_RE, "")} | Dropped: ${today}`);
  return serializeTasks(model).replace(/\n{3,}/g, "\n\n");
}

const ORDER = { High: 0, Medium: 1, Low: 2 };

export function effectivePriority(task, today) {
  let auto = "Low";
  if (task.due) {
    const days = Math.round((Date.parse(task.due) - Date.parse(today)) / 86400000);
    if (days <= 3) auto = "High";
    else if (days <= 7) auto = "Medium";
  }
  return ORDER[task.priority] < ORDER[auto] ? task.priority : auto;
}
