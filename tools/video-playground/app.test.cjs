// Run from the repository root: node --test tools/video-playground/app.test.cjs
// jsdom is a development dependency of the frontend. No requests leave the process.
const { test } = require("node:test");
const assert = require("node:assert/strict");
const { readFileSync } = require("node:fs");
const { join, resolve } = require("node:path");
const { JSDOM } = require(require.resolve("jsdom", { paths: [resolve(__dirname, "../../frontend")] }));

const html = readFileSync(join(__dirname, "index.html"), "utf8");
const script = readFileSync(join(__dirname, "app.js"), "utf8");
const origin = "https://site.example";
const id = "video_existing";
const unknown = { id, status: "failed", error: {
  code: "submission_unknown",
  message: "Upstream submission could not be confirmed. Ask the operator to check the original task in the upstream task log before submitting again."
} };
const json = (value, status = 200) => new Response(JSON.stringify(value), { status });
const settle = () => new Promise(resolve => setImmediate(resolve));

function openPage(t, replies, saved = {}) {
  const dom = new JSDOM(html, { url: "http://127.0.0.1:8793", runScripts: "outside-only" });
  t.after(() => dom.window.close());
  const win = dom.window;
  const get = id => win.document.getElementById(id);
  const calls = [];
  win.AbortSignal = AbortSignal;
  win.AbortController = AbortController;
  win.HTMLMediaElement.prototype.pause = () => {};
  win.HTMLMediaElement.prototype.load = () => {};
  win.URL.createObjectURL = () => "blob:sample";
  win.URL.revokeObjectURL = () => {};
  for (const [key, value] of Object.entries(saved)) win.sessionStorage.setItem(key, value);
  win.fetch = async (path, options) => {
    calls.push({ path, options });
    assert.ok(replies.length, "Unexpected API request");
    return replies.shift();
  };
  win.eval(script);
  assert.equal(calls.length, 0, "opening a page must never issue an API request");
  function submitForm() {
    get("generator").dispatchEvent(new win.Event("submit", { cancelable: true, bubbles: true }));
  }
  function connect() {
    get("base").value = origin + "/v1";
    get("key").value = "example-placeholder-key";
    get("prompt").value = "private test prompt";
  }
  return { win, get, calls, submitForm, connect };
}

test("Flash standalone audio omits operation and uses the user's selected resolution", async t => {
  for (const [resolution, image] of [["720p", false], ["480p", false], ["720p", true]]) {
    const page = openPage(t, [json({ id: "fixture", status: "failed" })]);
    page.connect();
    const select = (id, value) => {
      page.get(id).value = value;
      page.get(id).dispatchEvent(new page.win.Event("change", { bubbles: true }));
    };
    select("provider", "second_video");
    select("model", "seedance-2.5-flash");
    assert.equal(page.get("resolution").value, "480p");
    if (resolution !== "480p") select("resolution", resolution);
    for (const kind of image ? ["audio", "image"] : ["audio"]) {
      page.get("addRef").click();
      const row = page.get("refs").lastElementChild;
      row.querySelector("select").value = kind;
      row.querySelector("input").value = "https://assets.example.com/" + (kind === "audio" ? "beat.mp3" : "coast.jpg");
    }
    page.submitForm();
    await settle();
    assert.equal(page.calls.length, 1);
    const body = JSON.parse(page.calls[0].options.body);
    assert.equal(body.resolution, resolution);
    assert.equal(body.media_inputs[0].role, "audio_reference");
    if (image) assert.equal(body.operation, "image_to_video");
    else assert.equal(Object.hasOwn(body, "operation"), false);
  }
});

test("unconfirmed task prioritizes lookup and restores only the task ID and site after refresh", async t => {
  const first = openPage(t, [json(unknown)]);
  first.connect();
  first.submitForm();
  await settle();
  assert.equal(first.calls.length, 1);
  assert.equal(first.get("phase").textContent, "提交结果待核对");
  assert.equal(first.get("generate").disabled, true);
  assert.equal(first.get("resume").disabled, false);
  assert.doesNotMatch(first.get("error").textContent, /upstream/i);
  assert.equal(first.win.document.documentElement.outerHTML.includes("YY2IMG"), false);
  assert.ok(first.get("resume").compareDocumentPosition(first.get("generate")) & first.win.Node.DOCUMENT_POSITION_FOLLOWING);

  const storage = first.win.sessionStorage;
  assert.equal(storage.length, 1);
  const storageKey = storage.key(0);
  const saved = storage.getItem(storageKey);
  assert.deepEqual(JSON.parse(saved), { id, base: origin });

  const page = openPage(t, [json(unknown), json({ id: "second", status: "completed" }),
    new Response("video", { headers: { "Content-Type": "video/mp4" } })], { [storageKey]: saved });
  assert.equal(page.get("taskId").value, id);
  assert.equal(page.get("base").value, origin);
  assert.equal(page.get("key").value, "");
  assert.equal(page.get("prompt").value, "");
  assert.equal(page.get("generate").disabled, true);
  page.connect();
  page.submitForm();
  assert.equal(page.calls.length, 0, "submitting the form must not silently create a second job");
  page.get("resume").click();
  await settle();
  assert.equal(page.calls[0].path, "/api/videos/" + id);
  assert.equal(page.calls[0].options.method, "GET");
  assert.equal(page.get("phase").textContent, "提交结果待核对");

  page.get("newDraft").click();
  assert.equal(page.calls.length, 1);
  assert.equal(page.get("taskId").value, id);
  assert.equal(page.get("generate").textContent, "确认生成新视频");
  page.submitForm();
  await settle();
  assert.deepEqual(page.calls.map(({ options }) => options.method), ["GET", "POST", "GET"]);
  assert.notEqual(first.calls[0].options.headers["Idempotency-Key"], page.calls[1].options.headers["Idempotency-Key"]);
  assert.equal(page.get("phase").textContent, "视频已就绪");
  assert.equal(page.get("video").hidden, false);
  assert.equal(page.get("taskId").value, "second");
});

test("capacity rejection stays editable but a genuinely ambiguous create retries the original request", async t => {
  const capacity = { error: { code: "video_no_eligible_account", submitted: false,
    message: "No eligible supplier accounts" } };
  const page = openPage(t, [json(capacity, 503), json({}, 502), json(unknown)]);
  page.connect();
  page.submitForm();
  await settle();
  assert.equal(page.get("phase").textContent, "未提交");
  assert.equal(page.get("base").disabled, false);
  assert.doesNotMatch(page.get("error").textContent, /supplier/i);
  page.submitForm();
  await settle();
  assert.equal(page.get("phase").textContent, "提交待确认");
  assert.equal(page.get("generate").textContent, "重试原提交");
  page.submitForm();
  await settle();
  assert.equal(page.calls.length, 3);
  assert.equal(page.calls[1].options.headers["Idempotency-Key"], page.calls[2].options.headers["Idempotency-Key"]);
  assert.equal(page.calls[1].options.body, page.calls[2].options.body);
});

test("a recorded task whose upstream submission was rejected is not shown as unconfirmed", async t => {
  const page = openPage(t, [json({ id, status: "failed", error: {
    code: "video_submission_rejected", message: "private-upstream-code"
  } })]);
  page.connect();
  page.submitForm();
  await settle();
  assert.equal(page.get("phase").textContent, "创建被拒绝");
  assert.equal(page.get("taskId").value, id);
  assert.match(page.get("status").textContent, /未受理/);
  assert.doesNotMatch(page.get("error").textContent, /private-upstream-code/);
  assert.equal(page.calls.length, 1);
});

test("pasting a task ID protects against accidental form submission and Enter queries it", async t => {
  const page = openPage(t, [json({ ...unknown, error: { message: unknown.error.message } })]);
  page.connect();
  const input = page.get("taskId");
  input.value = id;
  input.dispatchEvent(new page.win.Event("input", { bubbles: true }));
  assert.equal(page.get("generate").disabled, true);
  page.submitForm();
  assert.equal(page.calls.length, 0);
  input.dispatchEvent(new page.win.KeyboardEvent("keydown", { key: "Enter", cancelable: true, bubbles: true }));
  await settle();
  assert.deepEqual(page.calls.map(({ options }) => options.method), ["GET"]);
  assert.equal(page.get("phase").textContent, "提交结果待核对");
});
