// The format of a report. A report may hold only what is described here:
// one unknown field, or a value of another shape, and all of it is refused.
// So a panel cannot send, and the collector cannot store, a name or a password.

export const REPORT_MAX_BYTES = 1536;

const MODELS = ["ultra", "sdc2", "c2", "nmtv", "pro"];
// The words of `miniRestart` (USP Mini, docs/LOCAL_API.md).
const START_CAUSES = ["power", "low-power", "crash", "frozen", "button", "settings", "backup",
  "update", "factory", "wifi", "rescue-end", "after-crash", "wifi-stuck", "restart"];
// The names of `miniFails` and `miniFailSteps`.
const SOURCES = ["weather", "weather2", "air", "power", "targets", "map", "currency", "crypto",
  "fuel", "sports", "update", "shelly", "svitlobot", "backup"];
const STEPS = ["name", "connection", "tls", "answer", "refused", "wifi", "putOff"];
const FEATURES = ["alerts", "map", "weather", "weather2", "air", "power", "shelly", "currency",
  "crypto", "fuel", "sports", "svitlobot", "mqtt", "relay", "aida64", "history"];
// A line of the Wi-Fi journal (USP Mini, docs/WIFI_LOG.md).
const WIFI_LINE = new RegExp("^b[0-7] \\+\\d{1,5}s (boot|restart|seen|rssi|join|assoc|disc|fail|" +
  "ip|ap|chan|apclient|found|radio) \\d{1,3}$");

const U32 = 0xffffffff;

// Each function below makes a check: value -> true when the value is allowed.
const whole = (min, max) => (v) => Number.isInteger(v) && v >= min && v <= max;
const text = (pattern) => (v) => typeof v === "string" && pattern.test(v);
const oneOf = (words) => (v) => words.includes(v);
const list = (max, check) => (v) => Array.isArray(v) && v.length <= max && v.every(check);
const isObject = (v) => v !== null && typeof v === "object" && !Array.isArray(v);

/** An object with exactly the `needed` fields and any of the `optional` ones. */
function shape(needed, optional = {}) {
  const all = new Map(Object.entries({ ...needed, ...optional }));
  return (v) => isObject(v) &&
    Object.keys(needed).every((name) => Object.hasOwn(v, name)) &&
    Object.entries(v).every(([name, value]) => all.has(name) && all.get(name)(value));
}

/** Counters with names from a fixed list, for example {"weather": 3}. */
const counters = (names) => shape({}, Object.fromEntries(names.map((n) => [n, whole(1, U32)])));

const count = whole(0, U32);
const address = text(/^[0-9a-f]{8}$/);

const reportShape = shape({
  v: whole(1, 1),                             // version of this format
  id: text(/^[0-9a-f]{32}$/),                 // random number of the panel
  boot: count,                                // number of this start, higher at every start
  n: whole(1, U32),                           // number of the report since the start
  sec: whole(0, 31 * 86400),                  // seconds that the counters of this report cover
  up: count,                                  // seconds since the start
  model: oneOf(MODELS),
  fw: text(/^\d{1,3}\.\d{1,3}\.\d{1,3}(-[a-z0-9.-]{1,14})?$/),
  build: text(/^[0-9a-f]{8,16}$/),
  start: oneOf(START_CAUSES),
  starts: whole(0, 65535),                    // starts since the last report
  crashes: whole(0, 65535),                   // ... how many of them after a crash
  mem: shape({ free: count, low: count, block: count, stack: count }),
  wifi: shape(
    { rssi: whole(-127, 0), ch: whole(0, 200), drops: count, longest: count },
    { reason: whole(0, 255), reordered: count, lost: count, skips: count,
      log: list(31, text(WIFI_LINE)) }),
  alerts: shape({ all: count, good: count, memory: count, late: count }),
}, {
  crash: shape(                               // only addresses of the program, no memory contents
    { reason: whole(0, 255), up: count },
    { cause: whole(0, 255), at: address, data: address, trace: list(8, address) }),
  fails: counters(SOURCES),
  unsent: whole(1, U32),                      // requests that the panel did not send, no failure of a source
  steps: counters(STEPS),
  on: list(FEATURES.length, oneOf(FEATURES)),
  // Hours without a connection: [hours ago, lowest free memory, losses, starts].
  offline: list(48, (v) => Array.isArray(v) && v.length === 4 && v.every(count)),
});

/** Read a report. Returns the object, or null when anything in it is not allowed. */
export function readReport(body) {
  let report;
  try {
    report = JSON.parse(body);
  } catch {
    return null;
  }
  return reportShape(report) ? report : null;
}
