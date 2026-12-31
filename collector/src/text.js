// Small helpers: checksums, comparing secrets, days in Kyiv time.

/** SHA-256 of a text, as 64 hexadecimal digits. */
export async function sha256(text) {
  const bytes = new Uint8Array(await crypto.subtle.digest("SHA-256", new TextEncoder().encode(text)));
  return [...bytes].map((b) => b.toString(16).padStart(2, "0")).join("");
}

/** Compare two secrets. The time taken does not tell how much of them is the same. */
export async function sameSecret(a, b) {
  const [x, y] = await Promise.all([sha256(a), sha256(b)]);
  let difference = 0;
  for (let i = 0; i < x.length; i++) difference |= x.charCodeAt(i) ^ y.charCodeAt(i);
  return difference === 0;
}

const kyivDay = new Intl.DateTimeFormat("en-CA", { timeZone: "Europe/Kyiv", dateStyle: "short" });
const kyivHour = new Intl.DateTimeFormat("en-GB",
  { timeZone: "Europe/Kyiv", hour: "2-digit", hourCycle: "h23" });

/** The date in Kyiv, such as "2026-12-31", of a time in seconds. */
export const dayOf = (at) => kyivDay.format(at * 1000);

/** The time in seconds when the day of `at` began in Kyiv. */
export function dayStart(at) {
  // Go back hour by hour: right also on the days when the clocks change.
  let start = at - (at % 3600);
  while (kyivHour.format(start * 1000) !== "00") start -= 3600;
  return start;
}
