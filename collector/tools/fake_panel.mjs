// A made-up panel: sends reports to a collector, to try it without a real panel.
//
//   node tools/fake_panel.mjs http://localhost:8787 [reports] [seconds between them]
//
// The collector takes one report a minute from a panel, so 61 seconds is the default.
import { randomBytes, randomInt } from "node:crypto";
import { pathToFileURL } from "node:url";

const hex = (bytes) => randomBytes(bytes).toString("hex");

/** A report as the firmware makes it. `changes` replaces whole fields. */
export function makeReport(changes = {}) {
  return {
    v: 1, id: hex(16), boot: randomInt(2 ** 32), n: 1, sec: 900, up: 900,
    model: "ultra", fw: "0.7.1", build: "f6ddc6a4", start: "update", starts: 1, crashes: 0,
    mem: { free: 21400 + randomInt(900), low: 9200 + randomInt(900), block: 15200, stack: 1900 },
    wifi: { rssi: -60 - randomInt(9), ch: 3, drops: 0, longest: 0, reordered: 2, lost: 0, skips: 0,
      log: ["b1 +0s boot 4", "b1 +2s seen 3", "b1 +2s join 0", "b1 +5s ip 3"] },
    alerts: { all: 60, good: 59, memory: 1, late: 1200 },
    fails: { weather: 1 }, steps: { tls: 1 }, on: ["alerts", "map", "weather"],
    ...changes,
  };
}

/** Send a report. Returns the answer of the collector. */
export const sendReport = (server, key, report) => fetch(`${server}/v1/report`, {
  method: "POST", headers: { Authorization: `Bearer ${key}` }, body: JSON.stringify(report),
});

async function run([server, reports = "3", pause = "61"]) {
  if (!server) throw new Error("Usage: node tools/fake_panel.mjs <address> [reports] [seconds]");
  const key = hex(16), id = hex(16), boot = randomInt(2 ** 32);
  for (let n = 1; n <= Number(reports); n++) {
    if (n > 1) await new Promise((done) => setTimeout(done, Number(pause) * 1000));
    const answer = await sendReport(server, key, makeReport({ id, boot, n, up: n * 900, starts: n === 1 ? 1 : 0 }));
    console.log(`report ${n}: ${answer.status}`);
  }
}

if (import.meta.url === pathToFileURL(process.argv[1]).href) await run(process.argv.slice(2));
