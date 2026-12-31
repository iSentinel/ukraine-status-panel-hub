// Everything that touches the database.
import { dayOf, dayStart } from "./text.js";

const KEEP_REPORTS_SEC = 30 * 86400;
const KEEP_DAYS_SEC = 365 * 86400;
const SILENT_SEC = 86400;
const NEWEST_REPORTS = 50;                // shown in full on the page of a panel
export const MIN_GAP_SEC = 60;            // a panel may not report more often
const MAX_PANELS = 200;                   // enough room in the free database
const MAX_NEW_PER_DAY = 50;               // strangers cannot fill the list at once
const CRASH_MESSAGE_GAP_SEC = 3600;       // one message an hour from one panel

export const findPanel = (db, id) => db.prepare("SELECT * FROM panels WHERE id = ?").bind(id).first();

/** Add a panel. False when there are too many of them. */
export async function addPanel(db, id, keyHash, now) {
  const added = await db.prepare(
    `INSERT INTO panels (id, key_hash, first_at, last_at) SELECT ?1, ?2, ?3, 0
     WHERE (SELECT count(*) FROM panels) < ?4
       AND (SELECT count(*) FROM panels WHERE first_at > ?3 - 86400) < ?5
     ON CONFLICT (id) DO NOTHING`)
    .bind(id, keyHash, now, MAX_PANELS, MAX_NEW_PER_DAY).run();
  return added.meta.changes === 1;
}

/** Store a report. The same report sent again replaces the first one. */
export function saveReport(db, report, now) {
  const body = JSON.stringify(report);
  return db.batch([
    db.prepare("INSERT OR REPLACE INTO reports (panel, boot, n, at, body) VALUES (?, ?, ?, ?, ?)")
      .bind(report.id, report.boot, report.n, now, body),
    db.prepare("UPDATE panels SET last_at = ?, last_body = ?, silence_told = 0 WHERE id = ?")
      .bind(now, body, report.id),
  ]);
}

/** True when a message about a crash of this panel is due; remembers that it was sent. */
export async function claimCrashMessage(db, id, now) {
  const claimed = await db.prepare(
    "UPDATE panels SET crash_told_at = ?1 WHERE id = ?2 AND crash_told_at <= ?1 - ?3")
    .bind(now, id, CRASH_MESSAGE_GAP_SEC).run();
  return claimed.meta.changes === 1;
}

/** Delete a panel with everything that it ever sent. */
export function deletePanel(db, id) {
  return db.batch([
    db.prepare("DELETE FROM reports WHERE panel = ?").bind(id),
    db.prepare("DELETE FROM days WHERE panel = ?").bind(id),
    db.prepare("DELETE FROM panels WHERE id = ?").bind(id),
  ]);
}

/** All panels, each with its newest report and the sums of the last 24 hours. */
export async function listPanels(db, now) {
  const [panels, sums] = await db.batch([
    db.prepare("SELECT id, first_at, last_at, last_body FROM panels"),
    db.prepare(
      `SELECT panel, sum(body ->> 'starts') AS starts, sum(body ->> 'crashes') AS crashes,
        sum(body ->> '$.wifi.drops') AS drops, min(body ->> '$.mem.low') AS low
       FROM reports WHERE at > ? GROUP BY panel`).bind(now - 86400),
  ]);
  const byPanel = new Map(sums.results.map(({ panel, ...day }) => [panel, day]));
  return panels.results.map(({ last_body, ...panel }) =>
    ({ ...panel, last: JSON.parse(last_body), day: byPanel.get(panel.id) ?? null }));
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
