// The collector in the local copy of Cloudflare Workers, with a real database.
import assert from "node:assert/strict";
import { createServer } from "node:http";
import { after, before, beforeEach, test } from "node:test";
import { chromium } from "playwright";
import { createTestHarness } from "wrangler";
import * as store from "../src/store.js";
import { sha256 } from "../src/text.js";
import { makeReport, sendReport } from "../tools/fake_panel.mjs";

const PASSWORD = "a-long-test-password";
const KEY = "0123456789abcdef0123456789abcdef";
const OTHER_KEY = "f".repeat(32);
const owner = { Authorization: "Basic " + btoa(`owner:${PASSWORD}`) };
const messages = [];
let telegram, server, url, worker, db;

before(async () => {
  telegram = createServer(async (request, answer) => {
    let body = "";
    for await (const part of request) body += part;
    messages.push({ path: request.url, ...JSON.parse(body) });
    answer.end("{}");
  });
  await new Promise((done) => telegram.listen(0, "127.0.0.1", done));
  server = createTestHarness({ workers: [{
    configPath: new URL("../wrangler.jsonc", import.meta.url),
    vars: { TELEGRAM_SERVER: `http://127.0.0.1:${telegram.address().port}` },
    secrets: { ADMIN_PASSWORD: PASSWORD, TELEGRAM_TOKEN: "token", TELEGRAM_CHAT: "42" },
  }] });
  url = (await server.listen()).url.origin;
  worker = server.getWorker();
  await worker.applyD1Migrations("DB");
  db = (await worker.getEnv()).DB;
});
after(async () => { await server?.close(); telegram?.close(); });
beforeEach(async () => {
  messages.length = 0;
  for (const name of ["reports", "days", "panels"]) await db.prepare(`DELETE FROM ${name}`).run();
});

const send = async (report, key = KEY) => (await sendReport(url, key, report)).status;
const rows = async (sql) => (await db.prepare(sql).all()).results;
/** Let the panel send again without the wait of a minute. */
const passMinute = () => db.prepare("UPDATE panels SET last_at = last_at - 60").run();
const cron = (at) => worker.scheduled({ scheduledTime: new Date(at * 1000), cron: "17 * * * *" });
const until = async (check) => {
  for (let i = 0; i < 50 && !check(); i++) await new Promise((done) => setTimeout(done, 50));
};

test("a report is stored without the address of the sender", async () => {
  const report = makeReport();
  assert.equal(await send(report), 204);
  const [row] = await rows("SELECT * FROM reports");
  assert.deepEqual(JSON.parse(row.body), report);
  assert.deepEqual(Object.keys(row).sort(), ["at", "body", "boot", "n", "panel"]);
  const [panel] = await rows("SELECT * FROM panels");
  assert.ok(!JSON.stringify(panel).includes(KEY), "the key itself is not stored");
});

test("anything that is not in the format is refused", async () => {
  const good = makeReport();
  const bad = {
    "unknown field": { ...good, ssid: "Home" },
    "unknown field inside": { ...good, wifi: { ...good.wifi, ssid: "Home" } },
    "text in the journal": { ...good, wifi: { ...good.wifi, log: ["b1 +2s join Home"] } },
    "text as the version": { ...good, fw: "my password" },
    "unknown source": { ...good, fails: { "192.168.1.5": 1 } },
    "name from the prototype": { ...good, fails: { constructor: 1 } },
    "text for a number": { ...good, up: "900" },
    "fraction": { ...good, up: 1.5 },
    "missing field": { ...good, mem: undefined },
    "long list": { ...good, offline: Array(49).fill([1, 1, 1, 1]) },
    "memory contents": { ...good, crash: { reason: 2, up: 5, stack: "00ff" } },
    "array": [good],
    "nothing": null,
  };
  for (const [name, report] of Object.entries(bad)) assert.equal(await send(report), 400, name);
  assert.equal((await rows("SELECT * FROM panels")).length, 0);
});

test("every optional field is accepted", async () => {
  assert.equal(await send(makeReport({
    crashes: 1, crash: { reason: 2, up: 77, cause: 28, at: "40201234", data: "00000000", trace: ["40201234"] },
    offline: [[3, 9000, 2, 0]],
    unsent: 2,
    steps: { name: 1, connection: 1, tls: 1, answer: 1, refused: 1, wifi: 1, putOff: 1 },
  })), 204);
});

test("limits: size, frequency, key, method", async () => {
  const report = makeReport();
  const post = (body, headers = { Authorization: `Bearer ${KEY}` }) =>
    fetch(`${url}/v1/report`, { method: "POST", headers, body });
  assert.equal((await post(" ".repeat(1537))).status, 413);
  assert.equal((await post("{", undefined)).status, 400);
  assert.equal((await post(JSON.stringify(report), {})).status, 401);
  assert.equal((await fetch(`${url}/v1/report`)).status, 405);
  assert.equal(await send(report), 204);
  assert.equal(await send({ ...report, n: 2 }), 429);
  assert.equal(await send({ ...report, n: 2 }, OTHER_KEY), 403);
  assert.equal((await rows("SELECT * FROM reports")).length, 1);
});

test("a body without a length is cut off at the limit", async () => {
  const body = ReadableStream.from(Array(4).fill(new Uint8Array(512).fill(32)));   // no Content-Length
  const answer = await fetch(`${url}/v1/report`,
    { method: "POST", headers: { Authorization: `Bearer ${KEY}` }, body, duplex: "half" });
  assert.equal(answer.status, 413);
});

test("of reports sent at the same moment one is taken", async () => {
  const report = makeReport();
  const answers = await Promise.all(Array.from({ length: 12 }, (_, i) => send({ ...report, n: i + 1 })));
  assert.deepEqual(answers.sort(), [204, ...Array(11).fill(429)]);
  assert.equal((await rows("SELECT * FROM reports")).length, 1);
});

test("two keys at the same moment: one of them gets the panel", async () => {
  const report = makeReport();
  const answers = await Promise.all([send(report, KEY), send(report, OTHER_KEY)]);
  assert.deepEqual(answers.sort(), [204, 403]);
});

test("a report that was under way during a deletion leaves nothing behind", async () => {
  const now = Math.floor(Date.now() / 1000);
  const [oldKey, newKey] = [await sha256(KEY), await sha256(OTHER_KEY)];
  const report = makeReport();
  assert.equal((await store.saveReport(db, report, oldKey, now - 120)).status, 204);
  assert.equal(await store.deletePanel(db, report.id, oldKey), true);
  const fresh = { ...report, up: 5 };
  assert.equal((await store.saveReport(db, fresh, newKey, now - 100)).status, 204);
  // The old request comes last: the panel has a new key now.
  assert.equal((await store.saveReport(db, { ...report, n: 9 }, oldKey, now)).status, 403);
  assert.equal(await store.deletePanel(db, report.id, oldKey), false);
  assert.deepEqual((await rows("SELECT body FROM reports")).map((r) => JSON.parse(r.body)), [fresh]);
  assert.deepEqual(JSON.parse((await rows("SELECT body FROM panels"))[0].body), fresh);
});

test("reports and deletions mixed: no report without its panel", async () => {
  const report = makeReport();
  const forget = () => fetch(`${url}/v1/forget`,
    { method: "POST", headers: { Authorization: `Bearer ${KEY}` }, body: report.id });
  await Promise.all(Array.from({ length: 30 }, (_, i) => i % 3 ? send({ ...report, n: i }) : forget()));
  assert.equal((await rows("SELECT * FROM reports WHERE panel NOT IN (SELECT id FROM panels)")).length, 0);
});

test("a repeat after midnight changes nothing, a late report is not the newest", async () => {
  const midnight = Date.UTC(2026, 11, 30, 22) / 1000;       // in Kyiv
  const key = await sha256(KEY);
  const report = makeReport({ boot: 7, n: 5, crashes: 1 });
  const save = (changes, at) => store.saveReport(db, { ...report, ...changes }, key, at);
  assert.deepEqual(await save({}, midnight - 60), { status: 204, isNew: true });
  assert.deepEqual(await save({ crashes: 9 }, midnight + 60), { status: 204, isNew: false });
  assert.deepEqual(await save({ n: 4 }, midnight + 120), { status: 204, isNew: true });
  assert.deepEqual(await save({ boot: 6, n: 80 }, midnight + 180), { status: 204, isNew: true });
  const [panel] = await rows("SELECT * FROM panels");
  assert.deepEqual([panel.boot, panel.n, panel.report_at, panel.last_at], [7, 5, midnight - 60, midnight + 180]);
  assert.deepEqual(JSON.parse(panel.body), report);
  await store.tidy(db, midnight + 3600);
  assert.deepEqual((await rows("SELECT day, crashes FROM days")), [{ day: "2026-12-30", crashes: 1 }]);
  const [listed] = await store.listPanels(db, midnight + 3600);
  assert.equal(listed.day.crashes, 3);                      // three different reports
  await save({ boot: 8, n: 1 }, midnight + 240);
  assert.equal((await rows("SELECT boot FROM panels"))[0].boot, 8);
});

test("strangers cannot add panels without end", async () => {
  const now = Math.floor(Date.now() / 1000);
  await db.batch(Array.from({ length: 50 }, (_, i) => db.prepare(
    "INSERT INTO panels (id, key_hash, first_at, last_at) VALUES (?, '', ?, ?)").bind(`p${i}`, now, now)));
  assert.equal(await send(makeReport()), 503);
});

test("a panel deletes its own data only", async () => {
  const report = makeReport();
  await send(report);
  const forget = async (key) => (await fetch(`${url}/v1/forget`,
    { method: "POST", headers: { Authorization: `Bearer ${key}` }, body: report.id })).status;
  assert.equal(await forget(OTHER_KEY), 403);
  assert.equal((await rows("SELECT * FROM reports")).length, 1);
  assert.equal(await forget(KEY), 204);
  assert.equal(await forget(KEY), 204);   // a repeat is not an error
  for (const name of ["reports", "panels", "days"]) assert.equal((await rows(`SELECT * FROM ${name}`)).length, 0);
});

test("a crash gives one message an hour", async () => {
  const report = makeReport({ crashes: 2, start: "crash", crash: { reason: 2, up: 77, at: "40201234" } });
  await send(report);
  await passMinute();
  await send({ ...report, n: 2 });
  await until(() => messages.length > 0);
  assert.equal(messages.length, 1);
  assert.equal(messages[0].path, "/bottoken/sendMessage");
  assert.match(messages[0].text, new RegExp(report.id.slice(0, 8).toUpperCase()));
});

test("only the panel with the current key takes the message about its crash", async () => {
  const now = Math.floor(Date.now() / 1000);
  const report = makeReport();
  const [oldKey, newKey] = [await sha256(KEY), await sha256(OTHER_KEY)];
  await store.saveReport(db, report, newKey, now);
  assert.equal(await store.claimCrashMessage(db, report.id, oldKey, now), false);
  assert.equal(await store.claimCrashMessage(db, report.id, newKey, now), true);
});

test("hourly work: totals of the day in Kyiv, old data, silent panels", async () => {
  const now = Date.UTC(2026, 11, 31, 1) / 1000;             // 03:00 in Kyiv
  const id = "a".repeat(32);
  const add = (at, n, changes) => db.prepare("INSERT INTO reports VALUES (?, 1, ?, ?, ?)")
    .bind(id, n, at, JSON.stringify(makeReport({ id, n, ...changes })));
  await db.batch([
    db.prepare("INSERT INTO panels (id, key_hash, first_at, last_at) VALUES (?, '', 1, ?)").bind(id, now - 90000),
    add(now - 31 * 86400, 1),
    add(now - 27.5 * 3600, 2),                             // 23:30 on 29 December
    add(now - 26.5 * 3600, 3, { crashes: 1 }),             // 00:30 on 30 December
    add(now - 3.5 * 3600, 4, { crashes: 2 }),              // 23:30 on 30 December
    add(now - 2.5 * 3600, 5),                              // 00:30 on 31 December
  ]);
  await cron(now);
  await cron(now + 3600);
  const days = await rows("SELECT * FROM days");
  assert.equal(days.length, 1);
  assert.deepEqual([days[0].day, days[0].reports, days[0].crashes, days[0].checks], ["2026-12-30", 2, 3, 120]);
  assert.deepEqual((await rows("SELECT n FROM reports ORDER BY n")).map((r) => r.n), [2, 3, 4, 5]);
  assert.equal(messages.length, 1);
  assert.match(messages[0].text, /AAAAAAAA/);
});

test("the page of the owner needs the password", async () => {
  const wrong = { Authorization: "Basic " + btoa("owner:wrong") };
  for (const path of ["/", "/api/panels", `/api/panels/${"a".repeat(32)}`]) {
    assert.equal((await fetch(url + path)).status, 401, path);
    assert.equal((await fetch(url + path, { headers: wrong })).status, 401, path);
    assert.equal((await fetch(url + path, { headers: owner })).status, 200, path);
  }
  const report = makeReport();
  await send(report);
  const remove = `${url}/api/panels/${report.id}/delete`;
  assert.equal((await fetch(remove, { method: "POST", headers: owner })).status, 415);
  assert.equal((await rows("SELECT * FROM panels")).length, 1);
});

test("the page shows the panels and one panel", async () => {
  const report = makeReport({ crashes: 1 });
  await send(report);
  await passMinute();
  await db.prepare("UPDATE reports SET at = at - 900").run();
  await send({ ...report, n: 2, mem: { ...report.mem, low: 8000 }, wifi: { ...report.wifi, drops: 3 } });
  const browser = await chromium.launch({ executablePath: process.env.CHROMIUM });
  try {
    const page = await browser.newPage({ httpCredentials: { username: "owner", password: PASSWORD },
      viewport: { width: 390, height: 800 } });
    const errors = [];
    page.on("pageerror", (error) => errors.push(error.message));
    page.on("console", (line) => line.type() === "error" && errors.push(line.text()));
    page.on("dialog", (dialog) => dialog.accept());
    await page.goto(url);
    await page.getByRole("button", { name: report.id.slice(0, 8).toUpperCase() }).click();
    await page.getByRole("heading", { name: "Последние отчёты" }).waitFor();
    assert.equal(await page.locator("svg").count(), 4);
    assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), "fits a phone");
    if (process.env.SHOTS) await page.screenshot({ path: `${process.env.SHOTS}/one.png`, fullPage: true });
    await page.getByRole("button", { name: "Все кубики" }).click();
    await page.getByRole("table").waitFor();
    if (process.env.SHOTS) {
      await page.setViewportSize({ width: 1000, height: 300 });
      await page.screenshot({ path: `${process.env.SHOTS}/all.png` });
    }
    await page.goto(`${url}/#${report.id}`);
    await page.getByRole("button", { name: "Удалить данные" }).click();
    await page.getByText("Отчётов ещё нет.").waitFor();
    assert.deepEqual(errors, []);
  } finally {
    await browser.close();
  }
});
