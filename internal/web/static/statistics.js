// The part "Statistics": alerts and power outages by days or by months.
'use strict';

const DAY = 86400; // seconds
const DAYS_SHOWN = 30;
const MONTHS_SHOWN = 12;

let counted; // the last answer: { today, days }, or null when there was none

/** Noon of a date such as 2026-12-31, in seconds. It is always the time of UTC, so a date never moves. */
const noonOf = (date) => Date.parse(`${date}T12:00:00Z`) / 1000;

/** A date in the chosen language; `parts` says how much of it. */
const dateText = (time, parts) => new Date(time * 1000).toLocaleDateString(texts.locale, { ...parts, timeZone: 'UTC' });

/** The dates of the last 30 days, or the last 12 months as 2026-12. */
function periods(today, isYear) {
  if (!isYear) return Array.from({ length: DAYS_SHOWN }, (_, i) => new Date((noonOf(today) - (DAYS_SHOWN - 1 - i) * DAY) * 1000).toISOString().slice(0, 10));
  const [year, month] = today.split('-').map(Number);
  return Array.from({ length: MONTHS_SHOWN }, (_, i) => new Date(Date.UTC(year, month - MONTHS_SHOWN + i, 1)).toISOString().slice(0, 7));
}

/** Adds up the days of every period: how many, how long and how much is known. */
function sumsOf(what, isYear) {
  return periods(counted.today, isYear).map((period) => {
    const sum = { time: noonOf(isYear ? `${period}-15` : period), n: 0, s: 0, k: 0 };
    for (const day of counted.days.filter(({ d }) => d.startsWith(period))) {
      for (const part of ['n', 's', 'k']) sum[part] += day[what][part];
    }
    return { ...sum, value: sum.k ? sum.s / 3600 : null };
  });
}

/** The words above a graph: how many, how long together and on average. */
function sumText(points) {
  const all = (part) => points.reduce((sum, point) => sum + point[part], 0);
  const [n, s, k] = ['n', 's', 'k'].map(all);
  if (!k) return texts.noData;
  const words = [`${texts.times}: ${n}`, `${texts.altogether}: ${duration(s)}`];
  if (n) words.push(`${texts.onAverage}: ${duration(s / n)}`);
  return [...words, `${texts.knownTime}: ${duration(k)}`].join(' · ');
}

/** The card with the graph of alerts or of outages. */
function sumCard(what, isYear) {
  const points = sumsOf(what, isYear);
  const made = element('article', 'card');
  const plot = element('div', 'plot');
  const step = isYear ? 30.4 * DAY : DAY;
  const marks = niceMarks(Math.max(1, ...points.map(({ value }) => value ?? 0)));
  const title = `${texts.statistics[what]}, ${texts.hours}`;
  const timeText = (time) => dateText(time, isYear ? { month: 'long', year: 'numeric' } : { dateStyle: 'medium' });
  const full = (value, point) => `${duration(point.s)}, ${texts.times}: ${point.n}`;
  made.append(element('h3', '', title), element('p', 'address', sumText(points)), plot, valueTable(points, { full }, timeText));
  const draw = () => drawChart(plot, {
    title, points, step, isBars: true, isCalendar: true, marks, low: 0, high: marks.at(-1), short: String, full, timeText,
    from: points[0].time - step / 2, to: points.at(-1).time + step / 2,
    timeMark: (time) => dateText(time, isYear ? { month: 'short' } : { day: 'numeric', month: 'numeric' }),
  });
  return { made, draw };
}

/** Draws the graphs of the last answer, or says why there are none. */
function drawStatistics() {
  if (byId('statistics').hidden || counted === undefined) return;
  byId('statisticsPeriod').ariaLabel = texts.period;
  byId('statisticsPanel').ariaLabel = texts.panel;
  byId('statisticsNote').hidden = Boolean(counted?.days.length);
  byId('statisticsNote').textContent = counted ? texts.noStatistics : texts.statisticsLost;
  const isYear = byId('statisticsPeriod').value === 'year';
  const cards = counted?.days.length ? ['alert', 'power'].map((what) => sumCard(what, isYear)) : [];
  byId('sums').replaceChildren(...cards.map((card) => card.made));
  for (const card of cards) card.draw(); // now they know their width
}

/** Asks the Hub for the days of the chosen panel. */
async function readStatistics() {
  const panel = byId('statisticsPanel').value;
  if (byId('statistics').hidden || !panel) return;
  let answer = null;
  try {
    const reply = await fetch(`api/statistics?${new URLSearchParams({ panel })}`, { signal: AbortSignal.timeout(TIMEOUT_MS) });
    if (!reply.ok) throw new Error(`HTTP ${reply.status}`);
    answer = await reply.json();
  } catch (error) {
    console.warn('The statistics were not read:', error);
  }
  if (panel !== byId('statisticsPanel').value) return; // another one was chosen meanwhile
  counted = answer;
  drawStatistics();
}

byId('statisticsPanel').addEventListener('change', readStatistics);
byId('statisticsPeriod').addEventListener('change', drawStatistics);
document.addEventListener('part', readStatistics);
document.addEventListener('panels', readStatistics);
document.addEventListener('language', drawStatistics);
window.addEventListener('resize', () => counted && drawStatistics());
setInterval(readStatistics, HISTORY_MS);
