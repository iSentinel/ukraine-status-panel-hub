// Collector of the reports of the diagnostic firmware (Cloudflare Worker).
//
//   POST /v1/report          a panel sends a report
//   POST /v1/forget          a panel deletes everything it has sent
//   GET  /                   the page of the owner, with a password
//   GET  /api/panels         its data: all panels
//   GET  /api/panels/<id>    its data: one panel
//   POST /api/panels/<id>/delete
//
// Nothing here can give a command to a panel: the answers have no body.
import page from "./page.html";
import { REPORT_MAX_BYTES, readReport } from "./report.js";
import * as store from "./store.js";
import { crashText, silenceText, tell } from "./telegram.js";
import { sameSecret, sha256 } from "./text.js";

const PASSWORD_MIN = 16;
const PAGE_HEADERS = {
  "Content-Type": "text/html; charset=utf-8",
  "Content-Security-Policy": "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; " +
    "connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'",
  "Cache-Control": "no-store",
  "Referrer-Policy": "no-referrer",
};

const empty = (status) => new Response(null, { status });
const json = (data) => Response.json(data, { headers: { "Cache-Control": "no-store" } });

/** The body of a request, or null when it is too long. Reads no more than the limit. */
async function readBody(request) {
  const decoder = new TextDecoder();
  let size = 0, body = "";
  for await (const part of request.body ?? []) {
    size += part.byteLength;
    if (size > REPORT_MAX_BYTES) return null;   // leaving the loop cancels the rest
    body += decoder.decode(part, { stream: true });
  }
  return body + decoder.decode();
}

/** The key of the panel: "Authorization: Bearer <32 hexadecimal digits>". */
const readKey = (request) =>
  /^Bearer ([0-9a-f]{32})$/.exec(request.headers.get("Authorization") ?? "")?.[1];

/** Take a report. The first one of a panel also sets its key. */
async function takeReport(request, env, ctx) {
  const key = readKey(request);
  if (!key) return empty(401);
  const body = await readBody(request);
  if (body === null) return empty(413);
  const report = readReport(body);
  if (!report) return empty(400);

  const now = Math.floor(Date.now() / 1000);
  const keyHash = await sha256(key);
  const { status, isNew } = await store.saveReport(env.DB, report, keyHash, now);
  if (isNew && report.crashes > 0 && (await store.claimCrashMessage(env.DB, report.id, keyHash, now)))
    ctx.waitUntil(tell(env, crashText(report)));
  return empty(status);
}

/** A panel asks to delete its data. An unknown panel gets the same answer: nothing is left. */
async function forgetPanel(request, env) {
  const key = readKey(request);
  if (!key) return empty(401);
  const body = await readBody(request);
  if (body === null) return empty(413);
  if (!/^[0-9a-f]{32}$/.test(body)) return empty(400);
  return empty((await store.deletePanel(env.DB, body, await sha256(key))) ? 204 : 403);
}

/** True when the request has the password of the owner (HTTP Basic, any user name). */
async function isOwner(request, env) {
  const encoded = /^Basic ([A-Za-z0-9+/=]+)$/.exec(request.headers.get("Authorization") ?? "")?.[1];
  if (!encoded) return false;
  try {
    const pair = new TextDecoder().decode(Uint8Array.from(atob(encoded), (c) => c.charCodeAt(0)));
    return await sameSecret(pair.slice(pair.indexOf(":") + 1), env.ADMIN_PASSWORD);
  } catch {
    return false;   // not Base64
  }
}

/** The page of the owner and its data. */
async function ownerPage(request, env, path) {
  if ((env.ADMIN_PASSWORD ?? "").length < PASSWORD_MIN)
    return new Response(`Set the secret ADMIN_PASSWORD, at least ${PASSWORD_MIN} characters.`, { status: 503 });
  if (!(await isOwner(request, env)))
    return new Response(null, { status: 401, headers: { "WWW-Authenticate": 'Basic realm="USP"' } });

  const now = Math.floor(Date.now() / 1000);
  const [, id, action] = /^\/api\/panels\/([0-9a-f]{32})(\/delete)?$/.exec(path) ?? [];
  if (request.method === "POST" && action) {
    // A form of another site cannot send this type, so it cannot delete anything.
    if (request.headers.get("Content-Type") !== "application/json") return empty(415);
    await store.deletePanel(env.DB, id);
    return empty(204);
  }
  if (request.method !== "GET") return empty(405);
  if (path === "/") return new Response(page, { headers: PAGE_HEADERS });
  if (path === "/api/panels") return json({ now, panels: await store.listPanels(env.DB, now) });
  if (id && !action) return json(await store.readPanel(env.DB, id, now));
  return empty(404);
}

export default {
  async fetch(request, env, ctx) {
    const path = new URL(request.url).pathname;
    if (path.startsWith("/v1/") && request.method !== "POST") return empty(405);
    if (path === "/v1/report") return takeReport(request, env, ctx);
    if (path === "/v1/forget") return forgetPanel(request, env);
    return ownerPage(request, env, path);
  },

  async scheduled(event, env) {
    const now = Math.floor(event.scheduledTime / 1000);
    await store.tidy(env.DB, now);
    const silent = await store.claimSilent(env.DB, now);
    if (silent.length) await tell(env, silenceText(silent));
  },
};
