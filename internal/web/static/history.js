// The part "History": graphs of one panel for a day, a week or a month.
'use strict';

const HISTORY_MS = 300000; // the Hub makes a new point every five minutes

let past = null; // the last answer: { step, points, days, panel }
let historyAsked = 0; // the number of the last request; older answers are dropped

const isHistoryOpen = () => !byId('history').hidden;

/** Date and time of a point; `parts` says how much of it. */
const pointTime = (time, parts) => new Date(time * 1000).toLocaleString(texts.locale, parts);

/** The names in the list of panels. The chosen one stays. */
function nameHistoryPanels(names) {
  const list = byId('historyPanel');
  if ([...list.options].map((option) => option.value).join('\n') === names.join('\n')) return;
  const chosen = list.value;
  list.replaceChildren(...names.map((name) => new Option(name, name)));
  if (names.includes(chosen)) list.value = chosen;
  readHistory();
}

/** Asks the Hub for the points of the chosen panel. */
async function readHistory() {
  const panel = byId('historyPanel').value;
  const days = Number(byId('historyDays').value);
  if (!isHistoryOpen() || !panel) return;
  const number = ++historyAsked;
  byId('charts').classList.add('waiting');
  let answer = null;
  try {
    const query = new URLSearchParams({ panel, days });
    const reply = await fetch(`api/history?${query}`, { signal: AbortSignal.timeout(TIMEOUT_MS) });
    if (!reply.ok) throw new Error(`HTTP ${reply.status}`);
    answer = { ...await reply.json(), days, panel };
  } catch (error) {
    console.warn('The history was not read:', error);
  }
  if (number !== historyAsked) return;
  past = answer;
  drawHistory();
}

/** Clean numbers for the lines of the memory graph, from zero up. */
function memoryMarks(highest) {
  const size = [5, 10, 20, 50, 100, 200, 500, 1000, 2000, 5000].find((step) => highest / 1024 / step <= 4) || 10000;
  const count = Math.max(1, Math.ceil(highest / 1024 / size));
  return Array.from({ length: count + 1 }, (_, i) => i * size * 1024);
}

/** What the three graphs show: the value of a point, the lines, the texts. */
function chartKinds() {
  const highest = Math.max(1, ...past.points.map((point) => point.h ?? 0));
  const percent = (value) => `${Math.round(value)} %`;
  return [
    { title: texts.heapChart, value: (point) => point.h ?? null, marks: memoryMarks(highest), short: (value) => String(value / 1024), full: kilobytes, unit: texts.kb, worst: Math.min },
    { title: texts.signalChart, value: (point) => point.s ?? null, marks: [-100, -80, -60, -40, -20], short: String, full: (value) => `${value} dBm`, unit: 'dBm', worst: Math.min },
    { title: texts.lostChart, value: (point) => (point.f ?? 0) / point.n * 100, marks: [0, 50, 100], short: String, full: percent, unit: '%', worst: Math.max, isBars: true },
  ];
}

/** The same values as a table, the newest first. It is made when it is opened. */
function valueTable(points, kind) {
  const made = element('details');
  made.append(element('summary', '', texts.table));
  made.addEventListener('toggle', () => {
    if (made.children.length > 1) return;
    const box = element('div', 'values');
    const table = element('table');
    for (const { time, value } of points.toReversed()) {
      const row = table.insertRow();
      row.insertCell().textContent = moment(time * 1000);
      row.insertCell().textContent = value === null ? '–' : kind.full(value);
    }
    box.append(table);
    made.append(box);
  });
  return made;
}

/** The card with one graph. */
function chartCard(kind) {
  const points = past.points.map((point) => ({ time: point.t, value: kind.value(point) }));
  const known = points.filter((point) => point.value !== null).map((point) => point.value);
  const made = element('article', 'card');
  const worst = known.length ? `${texts.worst}: ${kind.full(known.reduce((a, b) => kind.worst(a, b)))}` : texts.noData;
  const plot = element('div', 'plot');
  made.append(element('h3', '', `${kind.title}, ${kind.unit}`), element('p', 'address', worst), plot, valueTable(points, kind));
  const now = Date.now() / 1000;
  const mark = past.days === 1 ? { timeStyle: 'short' } : { day: 'numeric', month: 'numeric' };
  const draw = () => drawChart(plot, {
    ...kind, points, step: past.step, from: now - past.days * 86400, to: now,
    low: kind.marks[0], high: kind.marks.at(-1),
    timeMark: (time) => pointTime(time, mark), timeText: (time) => moment(time * 1000),
  });
  return { made, draw };
}

/** Draws the graphs of the last answer, or says why there are none. */
function drawHistory() {
  if (!isHistoryOpen()) return;
  byId('historyDays').ariaLabel = texts.period;
  byId('historyPanel').ariaLabel = texts.panel;
  const isEmpty = !past || !past.points.length;
  byId('historyNote').hidden = !isEmpty;
  byId('historyNote').textContent = past ? texts.noHistory : texts.historyLost;
  const cards = isEmpty ? [] : chartKinds().map(chartCard);
  byId('charts').classList.remove('waiting');
  byId('charts').replaceChildren(...cards.map((card) => card.made));
  for (const card of cards) card.draw(); // now they know their width
}

byId('historyDays').addEventListener('change', readHistory);
byId('historyPanel').addEventListener('change', readHistory);
document.addEventListener('part', readHistory);
document.addEventListener('language', () => past && drawHistory());
window.addEventListener('resize', () => past && drawHistory());
setInterval(readHistory, HISTORY_MS);
