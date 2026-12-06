// The offline note queue: notes written while the phone could not reach
// GitHub, held until an upload goes through. No DOM and no localStorage here;
// the caller passes them in.
//
//   load()             the stored queue, an array (anything else reads as empty)
//   save(items)        store the queue
//   send(dest, items)  upload one destination's notes, as a promise
//   newId()            a fresh unique id
//
// The store round-trips through JSON, so a note is known by its id and never
// by object identity.

const DESTS = ["inbox", "workout"];

export function createNoteQueue({ load, save, send, newId }) {
  let flushing = null;

  // The stored queue. Notes saved before ids existed get one, saved at once,
  // so the same note keeps the same id on every later read. A stored value
  // that is not a list reads as an empty queue.
  function items() {
    const loaded = load();
    const stored = Array.isArray(loaded) ? loaded : [];
    if (stored.every((i) => i.id)) return stored;
    const withIds = stored.map((i) => (i.id ? i : { ...i, id: newId() }));
    save(withIds);
    return withIds;
  }

  function add(note) {
    const item = { ...note, id: newId() };
    save([...items(), item]);
    return item;
  }

  // One upload per destination. A batch leaves the queue only after its upload
  // came back, and only the ids that were uploaded: a note queued during the
  // upload stays for the next flush. A failed upload or a failed save stops the
  // run. A batch counts as sent once its upload came back, even if the save
  // that removes it then fails.
  async function run() {
    let sent = 0;
    for (const dest of DESTS) {
      try {
        const batch = items().filter((i) => i.dest === dest);
        if (!batch.length) continue;
        await send(dest, batch);
        sent += batch.length;
        const uploaded = new Set(batch.map((i) => i.id));
        save(items().filter((i) => !uploaded.has(i.id)));
      } catch (error) {
        return { sent, error };
      }
    }
    return { sent, error: null };
  }

  // Always resolves { sent, error }: error is what send, load or save threw. A
  // flush that starts while one is in flight joins it, so no batch goes up twice.
  function flush() {
    if (!flushing) flushing = run().finally(() => { flushing = null; });
    return flushing;
  }

  return { items, add, flush };
}
