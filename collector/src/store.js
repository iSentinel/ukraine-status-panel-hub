// Everything that touches the database.
import { dayOf, dayStart } from "./text.js";

const KEEP_REPORTS_SEC = 30 * 86400;
const KEEP_DAYS_SEC = 365 * 86400;
const SILENT_SEC = 86400;
const NEWEST_REPORTS = 50;                // shown in full on the page of a panel
const MIN_GAP_SEC = 60;            // a panel may not report more often
const MAX_PANELS = 200;                   // enough room in the free database
const MAX_NEW_PER_DAY = 50;               // strangers cannot fill the list at once
const CRASH_MESSAGE_GAP_SEC = 3600;       // one message an hour from one panel

/**
 * Check the key and the pause of a panel and store its report, all in one transaction
 * (D1 runs a batch as one). So no other request can come between the check and the writing.
 *
 * @returns {{status: number, isNew: boolean}} the HTTP status, and whether the report was not known yet
 */
export async function saveReport(db, report, keyHash, now) {
  const { id, boot, n } = report;
  const body = JSON.stringify(report);
  const allowed = "id = ?1 AND key_hash = ?2 AND last_at <= ?3";
  const latest = now - MIN_GAP_SEC;
  const [, stored, accepted, panel] = await db.batch([
    // A new panel. Its last contact is 0, so the steps below take its first report.
    db.prepare(
      `INSERT INTO panels (id, key_hash, first_at, last_at) SELECT ?1, ?2, ?3, 0
       WHERE (SELECT count(*) FROM panels) < ?4
         AND (SELECT count(*) FROM panels WHERE first_at > ?3 - 86400) < ?5
       ON CONFLICT (id) DO NOTHING`).bind(id, keyHash, now, MAX_PANELS, MAX_NEW_PER_DAY),
    db.prepare(
      `INSERT INTO reports (panel, boot, n, at, body)
       SELECT id, ?4, ?5, ?6, ?7 FROM panels WHERE ${allowed}
       ON CONFLICT (panel, boot, n) DO NOTHING`).bind(id, keyHash, latest, boot, n, now, body),
    db.prepare(`UPDATE panels SET last_at = ?4, silence_told = 0 WHERE ${allowed}`)
      .bind(id, keyHash, latest, now),
    db.prepare("SELECT key_hash FROM panels WHERE id = ?").bind(id),
    // A late report does not replace a newer one.
    db.prepare(
      `UPDATE panels SET boot = ?4, n = ?5, report_at = ?3, body = ?6
       WHERE id = ?1 AND key_hash = ?2 AND last_at = ?3 AND (boot, n) < (?4, ?5)
         AND EXISTS (SELECT 1 FROM reports WHERE panel = ?1 AND boot = ?4 AND n = ?5 AND at = ?3)`)
      .bind(id, keyHash, now, boot, n, body),
  ]);
  if (accepted.meta.changes === 1) return { status: 204, isNew: stored.meta.changes === 1 };
  const owner = panel.results[0]?.key_hash;
  return { status: !owner ? 503 : owner !== keyHash ? 403 : 429, isNew: false };
}

/** True when a message about a crash of this panel is due; remembers that it was sent. */
export async function claimCrashMessage(db, id, keyHash, now) {
  const claimed = await db.prepare(
    "UPDATE panels SET crash_told_at = ?1 WHERE id = ?2 AND key_hash = ?4 AND crash_told_at <= ?1 - ?3")
    .bind(now, id, CRASH_MESSAGE_GAP_SEC, keyHash).run();
  return claimed.meta.changes === 1;
}

/**
 * Delete a panel with everything that it ever sent, in one transaction.
 * With `keyHash` only when the panel has this key. False when it has another one.
 */
export async function deletePanel(db, id, keyHash = null) {
  const owned = "(SELECT id FROM panels WHERE id = ?1 AND (?2 IS NULL OR key_hash = ?2))";
  const results = await db.batch([
    db.prepare(`DELETE FROM reports WHERE panel IN ${owned}`).bind(id, keyHash),
    db.prepare(`DELETE FROM days WHERE panel IN ${owned}`).bind(id, keyHash),
    db.prepare(`DELETE FROM panels WHERE id IN ${owned}`).bind(id, keyHash),
    db.prepare("SELECT 1 FROM panels WHERE id = ?").bind(id),
  ]);
  return results[3].results.length === 0;
}

/** All panels, each with its newest report and the sums of the last 24 hours. */
export async function listPanels(db, now) {
  const [panels, sums] = await db.batch([
    db.prepare("SELECT id, first_at, report_at, body FROM panels"),
    db.prepare(
      `SELECT panel, sum(body ->> 'starts') AS starts, sum(body ->> 'crashes') AS crashes,
        sum(body ->> '$.wifi.drops') AS drops, min(body ->> '$.mem.low') AS low
       FROM reports WHERE at > ? GROUP BY panel`).bind(now - 86400),
  ]);
  const byPanel = new Map(sums.results.map(({ panel, ...day }) => [panel, day]));
  return panels.results.map(({ body, ...panel }) =>
    ({ ...panel, last: JSON.parse(body), day: byPanel.get(panel.id) ?? null }));
}

/** One panel: numbers for the graphs, the newest reports as they came, daily totals. */
export async function readPanel(db, id, now) {
  const [points, reports, days] = await db.batch([
    // The database picks the numbers out: reading 30 days of reports here would take too long.
    db.prepare(
      `SELECT at, body ->> '$.mem.low' AS low, body ->> '$.wifi.rssi' AS rssi,
        body ->> '$.wifi.drops' AS drops, body ->> 'crashes' AS crashes
       FROM reports WHERE panel = ? AND at > ? ORDER BY at`).bind(id, now - KEEP_REPORTS_SEC),
    db.prepare("SELECT at, body FROM reports WHERE panel = ? ORDER BY at DESC LIMIT ?")
      .bind(id, NEWEST_REPORTS),
    db.prepare("SELECT * FROM days WHERE panel = ? ORDER BY day DESC").bind(id),
  ]);
  return {
    points: points.results,
    reports: reports.results.map(({ at, body }) => ({ at, ...JSON.parse(body) })),
    days: days.results,
  };
}

/** Hourly work: totals of yesterday, then old reports and totals are deleted. */
export function tidy(db, now) {
  const today = dayStart(now);
  const yesterday = dayStart(today - 1);
  return db.batch([
    db.prepare(
      `INSERT OR REPLACE INTO days
       SELECT panel, ?1, count(*), sum(body ->> 'starts'), sum(body ->> 'crashes'),
         sum(body ->> '$.wifi.drops'), sum(body ->> '$.alerts.all'), sum(body ->> '$.alerts.good'),
         min(body ->> '$.mem.low'), round(avg(body ->> '$.wifi.rssi'))
       FROM reports WHERE at >= ?2 AND at < ?3 GROUP BY panel`)
      .bind(dayOf(yesterday), yesterday, today),
    db.prepare("DELETE FROM reports WHERE at < ?").bind(now - KEEP_REPORTS_SEC),
    db.prepare("DELETE FROM days WHERE day < ?").bind(dayOf(now - KEEP_DAYS_SEC)),
    // A panel that is silent for a year goes together with its last totals.
    db.prepare("DELETE FROM panels WHERE last_at < ?").bind(now - KEEP_DAYS_SEC),
  ]);
}

/** Panels that sent nothing for a day. Each silence is returned only once. */
export async function claimSilent(db, now) {
  const silent = await db.prepare(
    `UPDATE panels SET silence_told = 1 WHERE silence_told = 0 AND last_at < ?
     RETURNING id, last_at`).bind(now - SILENT_SEC).all();
  return silent.results;
}
