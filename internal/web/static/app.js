// The page of USP Hub: reads /api/panels and draws the cards.
// Texts of the panels are only ever set as text, never as HTML.
'use strict';

const REFRESH_MS = 10000; // the Hub itself asks the panels once a minute
const TIMEOUT_MS = 8000;
const WEAK_SIGNAL = -80; // dBm, the same limit as on the panel's own screen
const LANGUAGE_KEY = 'usp-hub-language';

let data = null; // the last good answer of the Hub
let lost = false; // the Hub did not answer the last request
let texts = TEXTS.uk;

const byId = (id) => document.getElementById(id);

/** Makes an element with a class and a text. */
function element(tag, className, text) {
  const made = document.createElement(tag);
  if (className) made.className = className;
  if (text !== undefined) made.textContent = text;
  return made;
}

/** Time since the start: "3 d 4 h" or "4 h 5 min". */
function duration(seconds) {
  const minutes = Math.floor(seconds / 60);
  const hours = Math.floor(minutes / 60);
  if (hours >= 24) return `${Math.floor(hours / 24)} ${texts.days} ${hours % 24} ${texts.hours}`;
  if (hours) return `${hours} ${texts.hours} ${minutes % 60} ${texts.minutes}`;
  return `${minutes} ${texts.minutes}`;
}

/** Date and time in the time zone of the browser. */
function moment(text) {
  return new Date(text).toLocaleString(texts.locale, { dateStyle: 'short', timeStyle: 'medium' });
}

const kilobytes = (bytes) => `${(bytes / 1024).toFixed(1)} ${texts.kb}`;

/** Sources with their numbers: "weather: 3, fuel prices: 1". */
function sources(numbers, unit) {
  return Object.entries(numbers || {})
    .map(([name, number]) => `${texts.sources[name] || name}: ${number}${unit}`).join(', ');
}

/** The alert line and its colour. */
function alertRow(status) {
  const look = { clear: 'good', active: 'bad', 'stale-active': 'warn' }[status.miniAlert] || '';
  return [texts.alert, texts.alerts[status.miniAlert] || texts.unknown, look];
}

/** The line about a newer version, or nothing when the firmware does not say. */
function updateRow(status) {
  if (status.miniUpdate) return [texts.update, status.miniUpdate, 'warn'];
  if (status.miniUpdate === null) return null;
  return [texts.update, status.miniUpdateError ? texts.unknown : texts.updateNone];
}

/** All lines of a card: name, value, colour. Unknown values have no line. */
function rows(status) {
  const fails = sources(status.miniFails, '');
  const pauses = sources(status.miniPauses, ` ${texts.minutes}`);
  const fault = ['crash', 'frozen', 'after-crash', 'low-power', 'wifi-stuck'].includes(status.miniRestart);
  return [
    alertRow(status),
    [texts.firmware, `${status.version} (${status.variant})`],
    status.build && [texts.build, status.build.slice(0, 12)],
    updateRow(status),
    [texts.uptime, duration(status.uptime)],
    status.miniRestart && [texts.restart, texts.restarts[status.miniRestart] || status.miniRestart, fault ? 'warn' : ''],
    status.rssi !== null && [texts.signal, `${status.rssi} dBm`, status.rssi < WEAK_SIGNAL ? 'warn' : ''],
    status.heap !== null && [texts.heap, kilobytes(status.heap)],
    status.lowHeap !== null && [texts.lowHeap, kilobytes(status.lowHeap)],
    fails && [texts.fails, fails],
    pauses && [texts.pauses, pauses, 'warn'],
  ].filter(Boolean);
}

/** A panel as it is shown while the Hub is silent: nothing is known about now. */
function withoutHub(panel) {
  return { ...panel, state: 'unknown', shown: panel.shown && { ...panel.shown, reason: 'unknown' }, status: panel.status && { ...panel.status, miniAlert: 'unknown' } };
}

/** The word for the state of a panel and its colour. */
function stateOf(panel) {
  if (panel.state === 'online' && panel.reason) return [texts.missed, 'warn'];
  return [texts[panel.state], { online: 'good', offline: 'bad' }[panel.state] || ''];
}

/** The card of one panel. */
function card(panel) {
  const isOld = lost || panel.reason;
  const made = element('article', isOld ? 'card old' : 'card');
  const top = element('div', 'top');
  const [state, look] = stateOf(panel);
  top.append(element('h3', '', panel.name), element('span', `state ${look}`, state));
  const address = element('p', 'address');
  const link = element('a', '', panel.host);
  link.href = `http://${panel.host}/`;
  link.target = '_blank';
  link.rel = 'noreferrer';
  address.append(link);
  made.append(top, address);
  if (panel.reason) made.append(element('p', look, texts[panel.reason]));
  const list = element('dl');
  if (isOld && panel.seen) list.append(element('dt', '', texts.seen), element('dd', '', moment(panel.seen)));
  for (const [name, value, colour] of [...(panel.status ? rows(panel.status) : []), shownRow(panel)].filter(Boolean)) {
    list.append(element('dt', '', name), element('dd', colour, value));
  }
  made.append(list);
  return made;
}

/** What the Hub shows on the panel, and why the panel did not take it. */
function shownRow(panel) {
  if (!panel.shown) return null;
  const { source, reason } = panel.shown;
  if (!reason) return [texts.shows, source, ''];
  const text = texts.shownReasons[reason] || texts[reason];
  return [texts.shows, `${source}: ${text}`, 'warn'];
}

/** One value of a source as a text; a value that is not known is a dash. */
function valueText(item) {
  if (item.v === null) return '–';
  const digits = { maximumFractionDigits: item.d ?? 2, minimumFractionDigits: item.d ?? 0 };
  const value = typeof item.v === 'number' ? item.v.toLocaleString(texts.locale, digits) : item.v;
  return item.u ? `${value} ${item.u}` : value;
}

/** The card of one source of values. */
function sourceCard(source) {
  const isFresh = source.fresh && !lost;
  const made = element('article', isFresh ? 'card' : 'card old');
  const top = element('div', 'top');
  const state = source.screen ? (isFresh ? 'freshValues' : 'oldValues') : 'noValues';
  top.append(element('h3', '', source.screen ? source.screen.title : source.name),
    element('span', `state ${isFresh ? 'good' : ''}`, texts[state]));
  made.append(top, element('p', 'address', [source.name, source.screen?.status].filter(Boolean).join(' · ')));
  if (source.error) made.append(element('p', 'warn', source.error));
  const list = element('dl');
  for (const item of source.screen ? source.screen.items : []) {
    list.append(element('dt', '', item.name), element('dd', { ok: 'good', warn: 'warn', bad: 'bad' }[item.st] || '', valueText(item)));
  }
  if (source.seen) list.append(element('dt', '', texts.seen), element('dd', '', moment(source.seen)));
  made.append(list);
  return made;
}

/** The explanation of an event: a failure, a reason of a restart or a version. */
function eventDetail(event) {
  if (event.kind === 'offline') return texts[event.detail];
  if (event.kind === 'restart') return texts.restarts[event.detail] || event.detail;
  return event.detail;
}

/** One line of the list "What happened". */
function eventLine(event) {
  const line = element('li');
  const detail = eventDetail(event);
  line.append(element('time', '', moment(event.time)), element('strong', '', event.panel),
    ` ${texts.events[event.kind]}${detail ? `: ${detail}` : ''}`);
  return line;
}

/** Draws everything from the last answer in the chosen language. */
function draw() {
  for (const place of document.querySelectorAll('[data-text]')) place.textContent = texts[place.dataset.text];
  byId('problem').textContent = texts.lost;
  byId('problem').hidden = !lost;
  if (!data) return;
  const panels = lost ? data.panels.map(withoutHub) : data.panels;
  const online = panels.filter((panel) => panel.state === 'online').length;
  byId('summary').textContent = lost ? '' : texts.summary(online, panels.length);
  byId('panels').replaceChildren(...panels.map(card));
  byId('values').hidden = !data.sources.length;
  byId('sources').replaceChildren(...data.sources.map(sourceCard));
  const lines = data.events.toReversed().map(eventLine);
  byId('events').replaceChildren(...(lines.length ? lines : [element('li', '', texts.noEvents)]));
  byId('version').textContent = `USP Hub ${data.version}`;
}

/** Reads the Hub and draws the page, again and again. */
async function refresh() {
  try {
    const reply = await fetch('api/panels', { signal: AbortSignal.timeout(TIMEOUT_MS) });
    if (!reply.ok) throw new Error(`HTTP ${reply.status}`);
    data = await reply.json();
    lost = false;
  } catch (error) {
    console.warn('The Hub was not read:', error);
    lost = true;
  }
  draw();
  setTimeout(refresh, REFRESH_MS);
}

/** Switches the language and remembers it in this browser. */
function setLanguage(language) {
  texts = { ...TEXTS[language], locale: language };
  document.documentElement.lang = language;
  byId('language').value = language;
  localStorage.setItem(LANGUAGE_KEY, language);
  draw();
}

/** The language chosen before, else the one of the browser, else Ukrainian. */
function firstLanguage() {
  const wanted = [localStorage.getItem(LANGUAGE_KEY), navigator.language.slice(0, 2)];
  return wanted.find((language) => language in TEXTS) || 'uk';
}

byId('language').addEventListener('change', (event) => setLanguage(event.target.value));
setLanguage(firstLanguage());
refresh();
