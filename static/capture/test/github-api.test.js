import { test } from "node:test";
import assert from "node:assert/strict";
import { GitHubClient, utf8ToB64, b64ToUtf8 } from "../js/github-api.js";

const CFG = { owner: "Merlness", repo: "life-organizer", branch: "main", token: "tok" };

function fakeFetch(handlers) {
  const calls = [];
  const fn = async (url, opts = {}) => {
    calls.push({ url, opts });
    const h = handlers.shift();
    if (!h) throw new Error("unexpected fetch: " + url);
    return {
      ok: h.status >= 200 && h.status < 300,
      status: h.status,
      json: async () => h.body,
    };
  };
  fn.calls = calls;
  return fn;
}

test("utf8 base64 round-trips multibyte text", () => {
  const s = "café — naïve ✓";
  assert.equal(b64ToUtf8(utf8ToB64(s)), s);
});

// Native window.fetch throws "Illegal invocation" unless called with the
// global as its receiver. Emulate that strictness to pin the binding.
test("client invokes fetch with the global as receiver, never itself", async () => {
  function strictFetch() {
    if (this !== globalThis) throw new TypeError("Failed to execute 'fetch' on 'Window': Illegal invocation");
    return { ok: true, status: 200, json: async () => ({ content: utf8ToB64("x"), sha: "s" }) };
  }
  const gh = new GitHubClient(CFG, strictFetch);
  const file = await gh.getFile("inbox.md");
  assert.equal(file.content, "x");
});

test("getFile decodes content and returns sha", async () => {
  const fetch = fakeFetch([
    { status: 200, body: { content: utf8ToB64("hello\n"), sha: "abc" } },
  ]);
  const gh = new GitHubClient(CFG, fetch);
  const file = await gh.getFile("inbox.md");
  assert.equal(file.content, "hello\n");
  assert.equal(file.sha, "abc");
  assert.ok(fetch.calls[0].url.includes("/repos/Merlness/life-organizer/contents/inbox.md?ref=main"));
  assert.equal(fetch.calls[0].opts.headers.Authorization, "Bearer tok");
});

test("getFile throws with status on failure", async () => {
  const gh = new GitHubClient(CFG, fakeFetch([{ status: 404, body: {} }]));
  await assert.rejects(() => gh.getFile("nope.md"), /404/);
});

test("mutateFile gets, transforms, puts with sha, and resolves with the written content", async () => {
  const fetch = fakeFetch([
    { status: 200, body: { content: utf8ToB64("a\n"), sha: "s1" } },
    { status: 200, body: {} },
  ]);
  const gh = new GitHubClient(CFG, fetch);
  const written = await gh.mutateFile("tasks.md", (c) => c + "b\n", "msg");
  assert.equal(written, "a\nb\n", "caller can render the written state without a stale refetch");
  const put = fetch.calls[1];
  const body = JSON.parse(put.opts.body);
  assert.equal(put.opts.method, "PUT");
  assert.equal(b64ToUtf8(body.content), "a\nb\n");
  assert.equal(body.sha, "s1");
  assert.equal(body.message, "msg");
  assert.equal(body.branch, "main");
});

test("mutateFile rides out repeated conflicts with backoff", async () => {
  const fetch = fakeFetch([
    { status: 200, body: { content: utf8ToB64("v1\n"), sha: "s1" } },
    { status: 409, body: {} },
    { status: 200, body: { content: utf8ToB64("v1\n"), sha: "s1" } }, // stale read
    { status: 409, body: {} },
    { status: 200, body: { content: utf8ToB64("v2\n"), sha: "s2" } },
    { status: 200, body: {} },
  ]);
  const sleeps = [];
  const gh = new GitHubClient(CFG, fetch);
  await gh.mutateFile("inbox.md", (c) => c + "x\n", "msg", { sleep: async (ms) => sleeps.push(ms) });
  assert.equal(fetch.calls.length, 6);
  assert.equal(sleeps.length, 2, "slept between conflict retries");
  assert.ok(sleeps[1] > sleeps[0], "backoff grows");
});

test("concurrent mutateFile calls are serialized, never interleaved", async () => {
  const order = [];
  const fetch = async (url, opts = {}) => {
    const method = opts.method || "GET";
    order.push(method);
    if (method === "GET") return { ok: true, status: 200, json: async () => ({ content: utf8ToB64("x\n"), sha: "s" }) };
    return { ok: true, status: 200, json: async () => ({}) };
  };
  const gh = new GitHubClient(CFG, fetch);
  await Promise.all([
    gh.mutateFile("inbox.md", (c) => c + "a", "m1"),
    gh.mutateFile("inbox.md", (c) => c + "b", "m2"),
  ]);
  assert.deepEqual(order, ["GET", "PUT", "GET", "PUT"], "second write waits for the first");
});

test("createFile PUTs base64 content without a sha", async () => {
  const fetch = fakeFetch([{ status: 201, body: {} }]);
  const gh = new GitHubClient(CFG, fetch);
  await gh.createFile("drafts/linkedin/inbox/x/photo-1.jpg", "QkFTRTY0", "msg");
  const body = JSON.parse(fetch.calls[0].opts.body);
  assert.equal(fetch.calls[0].opts.method, "PUT");
  assert.equal(body.content, "QkFTRTY0");
  assert.equal(body.sha, undefined);
  assert.equal(body.branch, "main");
});

test("createFile throws on failure status", async () => {
  const gh = new GitHubClient(CFG, fakeFetch([{ status: 422, body: {} }]));
  await assert.rejects(() => gh.createFile("a.md", "QQ==", "m"), /422/);
});

test("listDir returns names and shas, empty array when the dir is missing", async () => {
  const fetch = fakeFetch([
    { status: 200, body: [{ name: "post-1.md", sha: "s1", type: "file" }, { name: "sub", sha: "s2", type: "dir" }] },
    { status: 404, body: {} },
  ]);
  const gh = new GitHubClient(CFG, fetch);
  assert.deepEqual(await gh.listDir("drafts/linkedin/ready"), [{ name: "post-1.md", sha: "s1", type: "file" }, { name: "sub", sha: "s2", type: "dir" }]);
  assert.deepEqual(await gh.listDir("drafts/linkedin/ready"), []);
});

test("deleteFile sends DELETE with the sha", async () => {
  const fetch = fakeFetch([{ status: 200, body: {} }]);
  const gh = new GitHubClient(CFG, fetch);
  await gh.deleteFile("drafts/linkedin/ready/post-1.md", "s1", "posted");
  assert.equal(fetch.calls[0].opts.method, "DELETE");
  assert.equal(JSON.parse(fetch.calls[0].opts.body).sha, "s1");
});

test("a failed mutateFile does not block later writes", async () => {
  const fetch = fakeFetch([
    { status: 200, body: { content: utf8ToB64("v\n"), sha: "s" } },
    { status: 500, body: {} },
    { status: 200, body: { content: utf8ToB64("v\n"), sha: "s" } },
    { status: 200, body: {} },
  ]);
  const gh = new GitHubClient(CFG, fetch);
  await assert.rejects(() => gh.mutateFile("inbox.md", (c) => c, "m1"), /500/);
  await gh.mutateFile("inbox.md", (c) => c, "m2"); // must not hang or reject
});

test("mutateFile re-applies the transform to fresh content after a conflict", async () => {
  const fetch = fakeFetch([
    { status: 200, body: { content: utf8ToB64("v1\n"), sha: "s1" } },
    { status: 409, body: {} },
    { status: 200, body: { content: utf8ToB64("v2\n"), sha: "s2" } },
    { status: 200, body: {} },
  ]);
  const gh = new GitHubClient(CFG, fetch);
  await gh.mutateFile("tasks.md", (c) => c + "x\n", "msg", { sleep: async () => {} });
  const secondPut = JSON.parse(fetch.calls[3].opts.body);
  assert.equal(b64ToUtf8(secondPut.content), "v2\nx\n", "transform re-applied to fresh content");
  assert.equal(secondPut.sha, "s2");
});

test("mutateFile gives up after exhausting retries and throws", async () => {
  const fetch = fakeFetch([
    { status: 200, body: { content: utf8ToB64("v1\n"), sha: "s1" } },
    { status: 409, body: {} },
    { status: 200, body: { content: utf8ToB64("v2\n"), sha: "s2" } },
    { status: 409, body: {} },
  ]);
  const gh = new GitHubClient(CFG, fetch);
  await assert.rejects(
    () => gh.mutateFile("tasks.md", (c) => c, "msg", { retries: 2, sleep: async () => {} }),
    /conflict/
  );
});

test("mutateFile surfaces transform errors without writing", async () => {
  const fetch = fakeFetch([
    { status: 200, body: { content: utf8ToB64("v1\n"), sha: "s1" } },
  ]);
  const gh = new GitHubClient(CFG, fetch);
  await assert.rejects(() => gh.mutateFile("tasks.md", () => { throw new Error("task not found"); }, "m"), /task not found/);
  assert.equal(fetch.calls.length, 1, "no PUT attempted");
});

// Right after a write the Contents API can serve the old file, so the line
// that a transform looks for is not there yet. retryTransform reads again.
const methods = (fetch) => fetch.calls.map((c) => c.opts.method || "GET");

function checkOffEggs(content) {
  if (!content.includes("- [ ] eggs")) throw new Error("That item changed. Refresh and try again.");
  return content.replace("- [ ] eggs", "- [x] eggs");
}

test("mutateFile with retryTransform runs a transform that threw again on a fresh read", async () => {
  const fetch = fakeFetch([
    { status: 200, body: { content: utf8ToB64("- [ ] milk\n"), sha: "old" } }, // stale read
    { status: 200, body: { content: utf8ToB64("- [ ] milk\n- [ ] eggs\n"), sha: "new" } },
    { status: 200, body: {} },
  ]);
  const gh = new GitHubClient(CFG, fetch);
  const written = await gh.mutateFile("shopping.md", checkOffEggs, "msg", { retryTransform: true, sleep: async () => {} });
  assert.equal(written, "- [ ] milk\n- [x] eggs\n");
  assert.deepEqual(methods(fetch), ["GET", "GET", "PUT"], "no PUT for the failed attempt");
  assert.equal(JSON.parse(fetch.calls[2].opts.body).sha, "new");
});

test("mutateFile with retryTransform throws the last transform error unchanged, and writes nothing", async () => {
  const read = { status: 200, body: { content: utf8ToB64("v1\n"), sha: "s1" } };
  const fetch = fakeFetch([read, read, read]);
  const gh = new GitHubClient(CFG, fetch);
  const thrown = [];
  const alwaysThrows = () => {
    thrown.push(new Error(`attempt ${thrown.length + 1}`));
    throw thrown.at(-1);
  };
  await assert.rejects(
    () => gh.mutateFile("shopping.md", alwaysThrows, "msg", { retryTransform: true, retries: 3, sleep: async () => {} }),
    (err) => err === thrown[2]
  );
  assert.deepEqual(methods(fetch), ["GET", "GET", "GET"]);
});

test("mutateFile with retryTransform waits as long as it does for conflicts", async () => {
  const read = { status: 200, body: { content: utf8ToB64("v1\n"), sha: "s1" } };
  const conflict = { status: 409, body: {} };
  const waitsFor = async (handlers, transform) => {
    const sleeps = [];
    const gh = new GitHubClient(CFG, fakeFetch(handlers));
    const opts = { retryTransform: true, retries: 3, sleep: async (ms) => sleeps.push(ms) };
    await assert.rejects(() => gh.mutateFile("shopping.md", transform, "msg", opts));
    return sleeps;
  };
  const conflictWaits = await waitsFor([read, conflict, read, conflict, read, conflict], (c) => c);
  const throwWaits = await waitsFor([read, read, read], () => { throw new Error("not there yet"); });
  assert.equal(conflictWaits.length, 2);
  assert.deepEqual(throwWaits, conflictWaits);
});

test("mutateFile without retryTransform fails at once, even when a second read would work", async () => {
  const fetch = fakeFetch([
    { status: 200, body: { content: utf8ToB64("- [ ] milk\n"), sha: "old" } },
    { status: 200, body: { content: utf8ToB64("- [ ] milk\n- [ ] eggs\n"), sha: "new" } },
    { status: 200, body: {} },
  ]);
  const sleeps = [];
  const gh = new GitHubClient(CFG, fetch);
  await assert.rejects(
    () => gh.mutateFile("shopping.md", checkOffEggs, "msg", { sleep: async (ms) => sleeps.push(ms) }),
    { message: "That item changed. Refresh and try again." }
  );
  assert.deepEqual(methods(fetch), ["GET"]);
  assert.deepEqual(sleeps, []);
});

test("apiBase reroutes requests to the proxy, default stays GitHub", async () => {
  const fetch1 = fakeFetch([{ status: 200, body: { content: utf8ToB64("x"), sha: "s" } }]);
  const gh1 = new GitHubClient({ ...CFG, apiBase: "https://merl-capture-api.fly.dev" }, fetch1);
  await gh1.getFile("tasks.md");
  assert.ok(fetch1.calls[0].url.startsWith("https://merl-capture-api.fly.dev/repos/Merlness/life-organizer/contents/tasks.md"));

  const fetch2 = fakeFetch([{ status: 200, body: { content: utf8ToB64("x"), sha: "s" } }]);
  const gh2 = new GitHubClient(CFG, fetch2);
  await gh2.getFile("tasks.md");
  assert.ok(fetch2.calls[0].url.startsWith("https://api.github.com/repos/"));
});

// For a file over 1 MB GitHub answers 200 with an empty content, encoding
// "none", and the real sha. Decoded as base64 that is an empty file, and a
// write built on it replaces the whole file with what the transform made from
// nothing. GitHub accepts that write, because the sha is right.
const OVER_1MB = { content: "", encoding: "none", sha: "big1", size: 1200000 };
const ZERO_BYTES = { content: "", encoding: "base64", sha: "empty1", size: 0 };

// The message is what the user reads in the status line. It has to name the
// file and give the reason. The wording is free.
function unreadable(path) {
  return (err) => {
    assert.ok(err.message.includes(path), `the message names the file, got: ${err.message}`);
    assert.match(err.message, /large|encoding/i);
    return true;
  };
}

test("getFile rejects when GitHub leaves the content out of a file over 1 MB", async () => {
  const gh = new GitHubClient(CFG, fakeFetch([{ status: 200, body: OVER_1MB }]));
  await assert.rejects(() => gh.getFile("tasks.md"), unreadable("tasks.md"), "an empty read came back as if the file were empty");
});

test("getFile rejects an encoding other than base64", async () => {
  const gh = new GitHubClient(CFG, fakeFetch([
    { status: 200, body: { content: "text", encoding: "utf-8", sha: "s1" } },
  ]));
  await assert.rejects(() => gh.getFile("tasks.md"), unreadable("tasks.md"), "content that is not base64 was decoded as base64");
});

test("getFile rejects an answer with no content string, and names the file", async () => {
  const gh = new GitHubClient(CFG, fakeFetch([
    { status: 200, body: { sha: "s1" } },
    { status: 200, body: { content: null, encoding: "base64", sha: "s1" } },
  ]));
  await assert.rejects(() => gh.getFile("tasks.md"), unreadable("tasks.md"));
  await assert.rejects(() => gh.getFile("tasks.md"), unreadable("tasks.md"));
});

test("mutateFile on a file over 1 MB rejects, never runs the transform, and sends no PUT", async () => {
  const fetch = fakeFetch([
    { status: 200, body: OVER_1MB },
    { status: 200, body: {} }, // GitHub would accept the write
  ]);
  const gh = new GitHubClient(CFG, fetch);
  const seen = [];
  const addTask = (c) => { seen.push(c); return c + "- [ ] one new task\n"; };
  await assert.rejects(() => gh.mutateFile("tasks.md", addTask, "msg"), unreadable("tasks.md"), "the write went through on an empty read");
  assert.deepEqual(seen, [], "the transform never runs on a stand-in for the file");
  assert.ok(!fetch.calls.some((c) => c.opts.method === "PUT"), "no PUT sent");
});

test("getFile reads a zero-byte file as an empty string with its sha", async () => {
  const gh = new GitHubClient(CFG, fakeFetch([{ status: 200, body: ZERO_BYTES }]));
  const file = await gh.getFile("notes.md");
  assert.equal(file.content, "");
  assert.equal(file.sha, "empty1");
});

test("mutateFile can write to a zero-byte file", async () => {
  const fetch = fakeFetch([
    { status: 200, body: ZERO_BYTES },
    { status: 200, body: {} },
  ]);
  const gh = new GitHubClient(CFG, fetch);
  const written = await gh.mutateFile("notes.md", (c) => c + "first line\n", "msg");
  const put = JSON.parse(fetch.calls[1].opts.body);
  assert.equal(written, "first line\n");
  assert.equal(b64ToUtf8(put.content), "first line\n");
  assert.equal(put.sha, "empty1");
});
