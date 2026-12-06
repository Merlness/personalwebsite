import { test } from "node:test";
import assert from "node:assert/strict";
import { createNoteQueue } from "../js/note-queue.js";

// The offline note queue, driven through its public API only. load and save
// stand in for localStorage, send stands in for the write to GitHub.

// The store round-trips through JSON, as localStorage does, so the queue can
// never lean on object identity between one load and the next.
// Every upload succeeds unless the test passes its own send.
// Storage works unless the test passes a beforeSave that throws: nothing is
// stored then, as when localStorage.setItem fails.
function makeQueue({ stored = [], send = async () => {}, beforeSave = () => {} } = {}) {
  let json = JSON.stringify(stored);
  const sends = [];
  const issuedIds = [];
  const queue = createNoteQueue({
    load: () => JSON.parse(json),
    save: (items) => { beforeSave(); json = JSON.stringify(items); },
    send: (dest, items) => {
      sends.push({ dest, items: items.map((i) => ({ ...i })) });
      return send(dest, items);
    },
    newId: () => {
      const id = `id-${issuedIds.length + 1}`;
      issuedIds.push(id);
      return id;
    },
  });
  return { queue, sends, issuedIds, stored: () => JSON.parse(json) };
}

// An upload that stays in flight until the test finishes it by hand.
// Uploads that start after finish() succeed at once.
function heldUpload() {
  let markStarted;
  let finish;
  const started = new Promise((resolve) => { markStarted = resolve; });
  const done = new Promise((resolve) => { finish = resolve; });
  return { send: () => { markStarted(); return done; }, started, finish };
}

const texts = (items) => items.map((i) => i.text);
const uploads = (sends) => sends.map((s) => [s.dest, texts(s.items)]);

// The bug this module exists to fix: the old flushQueue() cleared the queue by
// destination once the upload came back, so a note that went into the queue
// during the upload was deleted without ever being sent.
test("a note queued while its destination is uploading stays queued, and the next flush sends it", async () => {
  const upload = heldUpload();
  const { queue, sends, stored } = makeQueue({ send: upload.send });
  queue.add({ dest: "inbox", text: "written offline", ts: 1000 });

  const flushing = queue.flush();
  await upload.started;
  queue.add({ dest: "inbox", text: "written during the upload", ts: 2000 });
  upload.finish();
  await flushing;

  assert.deepEqual(texts(stored()), ["written during the upload"], "the late note is not cleared along with the batch");

  await queue.flush();

  assert.deepEqual(uploads(sends), [
    ["inbox", ["written offline"]],
    ["inbox", ["written during the upload"]],
  ], "the next flush sends the late note, and only that note");
  assert.deepEqual(stored(), [], "nothing is left once both uploads are done");
});

test("flush sends each destination's batch in queue order, inbox before workout, and empties the queue", async () => {
  const { queue, sends, stored } = makeQueue();
  const squat = queue.add({ dest: "workout", text: "squat 5x5", ts: 1000 });
  const call = queue.add({ dest: "inbox", text: "call Sam", ts: 2000 });
  const bench = queue.add({ dest: "workout", text: "bench 3x8", ts: 3000 });
  const coffee = queue.add({ dest: "inbox", text: "buy coffee", ts: 4000 });

  const result = await queue.flush();

  assert.deepEqual(sends, [
    { dest: "inbox", items: [call, coffee] },
    { dest: "workout", items: [squat, bench] },
  ], "one upload per destination, inbox first, notes in the order they were queued");
  assert.deepEqual(result, { sent: 4, error: null });
  assert.deepEqual(stored(), [], "the stored queue is empty");
  assert.deepEqual(queue.items(), [], "items() agrees with the store");
});

test("flush removes only the notes it uploaded, by id, even when another queued note has the same text and timestamp", async () => {
  const upload = heldUpload();
  const { queue, stored } = makeQueue({ send: upload.send });
  const uploaded = queue.add({ dest: "inbox", text: "buy coffee", ts: 1000 });

  const flushing = queue.flush();
  await upload.started;
  const twin = queue.add({ dest: "inbox", text: "buy coffee", ts: 1000 });
  upload.finish();
  await flushing;

  assert.notEqual(twin.id, uploaded.id, "identical notes are still two notes");
  assert.deepEqual(stored(), [twin], "the twin that was not uploaded is still queued");
});

test("a failed upload keeps its batch queued, skips later destinations, and reports the error without rejecting", async () => {
  const offline = new Error("Failed to fetch");
  const { queue, sends, stored } = makeQueue({ send: async () => { throw offline; } });
  queue.add({ dest: "inbox", text: "call Sam", ts: 1000 });
  queue.add({ dest: "workout", text: "squat 5x5", ts: 2000 });

  const result = await queue.flush();

  assert.deepEqual(uploads(sends), [["inbox", ["call Sam"]]], "workout is not attempted after inbox fails");
  assert.deepEqual(texts(stored()), ["call Sam", "squat 5x5"], "no note leaves the queue");
  assert.equal(result.sent, 0);
  assert.equal(result.error, offline, "the result carries the Error that send rejected with");
});

test("a batch uploaded before a later destination failed stays removed and is not sent again on retry", async () => {
  const offline = new Error("Failed to fetch");
  let workoutIsDown = true;
  const { queue, sends, stored } = makeQueue({
    send: async (dest) => { if (dest === "workout" && workoutIsDown) throw offline; },
  });
  queue.add({ dest: "inbox", text: "call Sam", ts: 1000 });
  queue.add({ dest: "workout", text: "squat 5x5", ts: 2000 });

  const failed = await queue.flush();

  assert.deepEqual(texts(stored()), ["squat 5x5"], "the inbox note is gone, the workout note waits");
  assert.equal(failed.sent, 1, "counts the note sent before the failure");
  assert.equal(failed.error, offline);

  workoutIsDown = false;
  const retried = await queue.flush();

  assert.deepEqual(uploads(sends), [
    ["inbox", ["call Sam"]],
    ["workout", ["squat 5x5"]],
    ["workout", ["squat 5x5"]],
  ], "the retry uploads the workout batch only, the inbox note is never sent twice");
  assert.deepEqual(retried, { sent: 1, error: null });
  assert.deepEqual(stored(), []);
});

// flushQueue() runs from the retry button, after a save, on the browser
// "online" event, and at app start. Two of those can land seconds apart.
test("two overlapping flushes upload each destination once and resolve with the same result", async () => {
  const upload = heldUpload();
  const { queue, sends, stored } = makeQueue({ send: upload.send });
  queue.add({ dest: "inbox", text: "call Sam", ts: 1000 });
  queue.add({ dest: "workout", text: "squat 5x5", ts: 2000 });

  const first = queue.flush();
  await upload.started;
  const second = queue.flush();
  upload.finish();
  const [firstResult, secondResult] = await Promise.all([first, second]);

  assert.deepEqual(uploads(sends), [
    ["inbox", ["call Sam"]],
    ["workout", ["squat 5x5"]],
  ], "no note is uploaded twice");
  assert.deepEqual(firstResult, { sent: 2, error: null });
  assert.deepEqual(secondResult, firstResult, "the second flush joins the first");
  assert.deepEqual(stored(), []);
});

test("legacy notes stored without an id are sent and cleared", async () => {
  const { queue, sends, stored } = makeQueue({
    stored: [
      { dest: "inbox", text: "old inbox note", ts: 1000 },
      { dest: "workout", text: "old workout note", ts: 2000 },
    ],
  });

  const result = await queue.flush();

  assert.deepEqual(uploads(sends), [
    ["inbox", ["old inbox note"]],
    ["workout", ["old workout note"]],
  ]);
  assert.deepEqual(result, { sent: 2, error: null });
  assert.deepEqual(stored(), []);
});

test("add gives each note a unique id from newId, keeps dest, text and ts, and persists it through save", () => {
  const { queue, issuedIds, stored } = makeQueue();

  const first = queue.add({ dest: "inbox", text: "call Sam", ts: 1000 });
  const second = queue.add({ dest: "workout", text: "squat 5x5", ts: 2000 });

  assert.deepEqual(first, { id: first.id, dest: "inbox", text: "call Sam", ts: 1000 });
  assert.deepEqual(second, { id: second.id, dest: "workout", text: "squat 5x5", ts: 2000 });
  assert.ok(issuedIds.includes(first.id) && issuedIds.includes(second.id), "ids come from newId");
  assert.notEqual(first.id, second.id);
  assert.deepEqual(stored(), [first, second], "both notes are saved, in the order they were added");
  assert.deepEqual(queue.items(), [first, second], "items() returns what was saved");
});

test("flush with an empty queue sends nothing", async () => {
  const { queue, sends } = makeQueue();

  const result = await queue.flush();

  assert.equal(sends.length, 0);
  assert.deepEqual(result, { sent: 0, error: null });
});

test("items gives legacy notes an id and saves it, so every note it returns has an id", () => {
  const legacy = [
    { dest: "inbox", text: "old inbox note", ts: 1000 },
    { dest: "workout", text: "old workout note", ts: 2000 },
  ];
  const { queue, stored } = makeQueue({ stored: legacy });

  const items = queue.items();

  assert.deepEqual(items.map(({ id, ...note }) => note), legacy, "the notes themselves are unchanged");
  assert.ok(items.every((i) => typeof i.id === "string" && i.id !== ""), "every note has an id");
  assert.notEqual(items[0].id, items[1].id, "ids are unique");
  assert.deepEqual(stored(), items, "the new ids are saved");
  assert.deepEqual(queue.items(), items, "a later read returns the same ids");
});

// The app's caller of flush() has no catch. A rejection there means the user
// sees no status line at all, so a storage failure has to come back in the
// result, the same way an upload failure does.
test("a storage failure after a good upload resolves with the error that save threw, and a later flush still works", async () => {
  const storageFull = new Error("The quota has been exceeded.");
  let storageWorks = true;
  const { queue, sends, stored } = makeQueue({
    beforeSave: () => { if (!storageWorks) throw storageFull; },
  });
  queue.add({ dest: "inbox", text: "call Sam", ts: 1000 });
  storageWorks = false;

  const result = await queue.flush().catch((rejection) => {
    assert.fail(`flush() rejected with "${rejection.message}", it must resolve with that error in its result`);
  });

  assert.deepEqual(uploads(sends), [["inbox", ["call Sam"]]], "the upload itself went through");
  assert.equal(result.error, storageFull, "the result carries the very object that save threw");
  assert.equal(result.sent, 1, "the note did go up, so it counts as sent");

  storageWorks = true;
  const later = await queue.flush();

  assert.equal(later.error, null, "the queue is not stuck on the failed flush");
  assert.deepEqual(stored(), [], "the queue drains once storage works again");
});

// The app reads the queue at boot. A stored value that is not a list, such as
// a damaged write or another version's format, must not stop the app there.
// Each call gets its own queue, so each one meets the bad value directly.
test("a stored value that is not an array is treated as an empty queue", async () => {
  const notArrays = [
    ["an object", { dest: "inbox", text: "not a list" }],
    ["a string", "corrupt"],
    ["a number", 7],
    ["null", null],
  ];
  for (const [label, value] of notArrays) {
    const reading = makeQueue({ stored: value });
    assert.deepEqual(reading.queue.items(), [], `items() is empty when the store holds ${label}`);

    const flushing = makeQueue({ stored: value });
    assert.deepEqual(await flushing.queue.flush(), { sent: 0, error: null }, `flush() has nothing to send when the store holds ${label}`);
    assert.equal(flushing.sends.length, 0, `no upload when the store holds ${label}`);

    const adding = makeQueue({ stored: value });
    const added = adding.queue.add({ dest: "inbox", text: "call Sam", ts: 1000 });
    assert.deepEqual(adding.stored(), [added], `add() stores a one-note array when the store holds ${label}`);
  }
});
