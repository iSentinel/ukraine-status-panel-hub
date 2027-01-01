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
const opened = new Set(); // names of the panels whose details are open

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

/** The words for an alert state. */
const alertText = (state) => texts.alerts[state] || texts.alerts.unknown;

/** The line about a newer version, or nothing when the firmware does not say. */
function updateRow(status) {
  if (status.miniUpdate) return [texts.update, status.miniUpdate, 'warn'];
  if (status.miniUpdate === null) return null;
  return [texts.update, status.miniUpdateError ? texts.unknown : texts.updateNone];
}

/** All lines of a card: name, value, colour. Unknown values have no line.
    The fourth value marks a line for the details; with a colour it stays outside. */
function rows(status) {
  const fails = sources(status.miniFails, '');
  const pauses = sources(status.miniPauses, ` ${texts.minutes}`);
  const fault = ['crash', 'frozen', 'after-crash', 'low-power', 'wifi-stuck'].includes(status.miniRestart);
  return [
    [texts.firmware, `${status.version} (${status.variant})`],
    status.build && [texts.build, status.build.slice(0, 12), '', true],
    updateRow(status),
    [texts.uptime, duration(status.uptime)],
    status.miniRestart && [texts.restart, texts.restarts[status.miniRestart] || status.miniRestart, fault ? 'warn' : '', true],
    status.rssi !== null && [texts.signal, `${status.rssi} dBm`, status.rssi < WEAK_SIGNAL ? 'warn' : ''],
    status.heap !== null && [texts.heap, kilobytes(status.heap), '', true],
    status.lowHeap !== null && [texts.lowHeap, kilobytes(status.lowHeap), '', true],
    fails && [texts.fails, fails, '', true],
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
  const alert = panel.status ? panel.status.miniAlert : 'unknown';
  const made = element('article', `card ${isOld ? 'old' : alert === 'active' ? 'on' : ''}`.trim());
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
  if (!panel.status) return made;
  made.append(element('p', 'big', alertText(alert)));
  const lines = [isOld && [texts.seen, moment(panel.seen)], ...rows(panel.status), shownRow(panel), eventsRow(panel), ...togetherRows(panel)].filter(Boolean);
  const isDetail = ([, , colour, detail]) => detail && !colour;
  made.append(table(lines.filter((line) => !isDetail(line))), details(panel.name, lines.filter(isDetail)));
  return made;
}

/** A list of names and values. */
function table(lines) {
  const list = element('dl');
  for (const [name, value, colour] of lines) {
    const line = element('div', 'kv');
    line.append(element('dt', '', name), element('dd', colour, value));
    list.append(line);
  }
  return list;
}

/** The part of a card that opens by a click; it stays open when the page is drawn again. */
function details(name, lines) {
  const made = element('details');
  made.open = opened.has(name);
  made.addEventListener('toggle', () => (made.open ? opened.add(name) : opened.delete(name)));
  made.append(element('summary', '', texts.details), table(lines));
  return made;
}

/** What the panel got from the Hub last, and why it did not take it. */
function shownRow(panel) {
  if (!panel.shown) return null;
  const { source, reason } = panel.shown;
  if (!reason) return [texts.shows, source, ''];
  const text = texts.shownReasons[reason] || texts[reason];
  return [texts.shows, `${source}: ${text}`, 'warn'];
}

/** The events of the calendars on the panel, and why it did not take them. */
function eventsRow(panel) {
  if (!panel.calendar) return null;
  const { count, reason } = panel.calendar;
  return reason ? [texts.calendarsTab, texts.eventsReasons[reason] || texts[reason], 'warn'] : [texts.calendarsTab, texts.eventCount(count)];
}

/** Which panel this one follows, and what it could not take over. */
function togetherRows(panel) {
  if (!panel.together) return [];
  const { main, reason, refused, absent } = panel.together;
  const isMain = main === panel.name;
  const text = reason ? texts.togetherReasons[reason] || texts[reason] : isMain ? texts.isMain : texts.asOn(main);
  const screens = (absent || []).map((screen) => texts.screens[screen] || screen).join(', ');
  return [
    [texts.together, text, reason && reason !== 'waiting' ? 'warn' : ''],
    screens && [texts.absentScreens, texts.turnOff(screens), 'warn'],
    refused && refused.length && [texts.refusedSettings, refused.join(', '), 'warn'],
  ].filter(Boolean);
}

/** One value of a source as a text; a value that is not known is a dash. */
function valueText(item) {
  if (item.v === null) return '–';
  const digits = { maximumFractionDigits: item.d ?? 2, minimumFractionDigits: item.d ?? 0 };
  const value = typeof item.v === 'number' ? item.v.toLocaleString(texts.locale, digits) : item.v;
  return item.u ? `${value} ${item.u}` : value;
}

/** The start of a card for data that the Hub reads itself. */
function dataCard(title, isFresh, isRead) {
  const made = element('article', isFresh ? 'card' : 'card old');
  const top = element('div', 'top');
  const state = isRead ? (isFresh ? 'freshValues' : 'oldValues') : 'noValues';
  top.append(element('h3', '', title), element('span', `state ${isFresh ? 'good' : ''}`, texts[state]));
  made.append(top);
  return made;
}

/** The card of one calendar. */
function calendarCard(calendar) {
  const made = dataCard(calendar.name, calendar.seen && !calendar.error && !lost, calendar.seen);
  if (calendar.error) made.append(element('p', 'warn', calendar.error));
  if (calendar.seen) made.append(table([[texts.nextDays, texts.eventCount(calendar.count)], [texts.seen, moment(calendar.seen)]]));
  return made;
}

/** The card of one source of values. */
function sourceCard(source) {
  const isFresh = source.fresh && !lost;
  const made = dataCard(source.screen ? source.screen.title : source.name, isFresh, source.screen);
  made.append(element('p', 'address', [source.name, source.screen?.status].filter(Boolean).join(' · ')));
  if (source.error) made.append(element('p', 'warn', source.error));
  // The colour of an old value would say something about now.
  const looks = isFresh ? { ok: 'good', warn: 'warn', bad: 'bad' } : {};
  const lines = (source.screen ? source.screen.items : []).map((item) => [item.name, valueText(item), looks[item.st]]);
  if (source.seen) lines.push([texts.seen, moment(source.seen)]);
  made.append(table(lines));
  return made;
}

/** One card of the overview; with a link it opens another part of the page. */
function tile(picture, name, big, small, look, link) {
  const made = element(link ? 'a' : 'div', `tile ${look}`.trim());
  if (link) made.href = link;
  const top = element('span', 'name', name);
  top.prepend(icon(picture));
  made.append(top, element('span', 'big', big), element('span', '', small));
  return made;
}

const names = (panels) => panels.map((panel) => panel.name).join(', ');

/** The alert of all panels: an alert of one counts, "no alert" needs a fresh answer of every panel. */
function alertTile(panels) {
  const known = panels.filter((panel) => panel.status && !panel.reason);
  for (const state of ['active', 'stale-active']) {
    const those = known.filter((panel) => panel.status.miniAlert === state);
    if (those.length) return tile('alert', texts.alert, alertText(state), names(those), state === 'active' ? 'on' : 'old');
  }
  const unclear = panels.filter((panel) => !known.includes(panel) || panel.status.miniAlert !== 'clear');
  const isClear = panels.length > 0 && !unclear.length;
  return tile('alert', texts.alert, alertText(isClear ? 'clear' : 'unknown'), names(unclear), isClear ? '' : 'old');
}

/** The cards at the top: panels, alert, values, the last event. */
function tiles(panels) {
  const online = panels.filter((panel) => panel.state === 'online').length;
  const silent = panels.filter((panel) => panel.state === 'offline');
  const made = [
    tile('panels', texts.panelsTitle, lost ? texts.unknown : texts.summary(online, panels.length),
      silent.length ? `${texts.offline}: ${names(silent)}` : '', lost ? 'old' : ''),
    alertTile(panels),
  ];
  if (data.sources.length) {
    const fresh = lost ? 0 : data.sources.filter((source) => source.fresh).length;
    made.push(tile('values', texts.valuesTab, lost ? texts.unknown : texts.freshOf(fresh, data.sources.length), '', fresh ? '' : 'old', '#values'));
  }
  const last = data.events.at(-1);
  if (last) made.push(tile('events', texts.lastEvent, `${last.panel} ${texts.events[last.kind]}`, moment(last.time), '', '#events'));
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

/** Hides the line of the menu for a part of the page that is not in use. */
function showLink(name, isShown) {
  const link = byId(name);
  if (link.hidden !== isShown) return;
  link.hidden = !isShown;
  openPart(); // the address may name this part
}

/** Draws everything from the last answer in the chosen language. */
function draw() {
  for (const place of document.querySelectorAll('[data-text]')) place.textContent = texts[place.dataset.text];
  byId('theme').ariaLabel = texts.theme;
  byId('problem').textContent = texts.lost;
  byId('problem').hidden = !lost;
  byId('dot').className = `dot ${lost ? 'bad' : data ? 'good' : ''}`;
  if (!data) return;
  const panels = lost ? data.panels.map(withoutHub) : data.panels;
  const online = panels.filter((panel) => panel.state === 'online').length;
  byId('summary').textContent = lost ? '' : texts.summary(online, panels.length);
  byId('tiles').replaceChildren(...tiles(panels));
  byId('panels').replaceChildren(...panels.map(card));
  showLink('valuesLink', data.sources.length > 0);
  showLink('calendarsLink', data.calendars.length > 0);
  showLink('copiesLink', data.copies);
  byId('calendarCards').replaceChildren(...data.calendars.map(calendarCard));
  byId('sources').replaceChildren(...data.sources.map(sourceCard));
  const lines = data.events.toReversed().map(eventLine);
  byId('lines').replaceChildren(...(lines.length ? lines : [element('li', '', texts.noEvents)]));
  for (const list of [byId('historyPanel'), byId('statisticsPanel')]) namePanels(list, data.panels.map((panel) => panel.name));
  byId('version').textContent = `USP Hub ${data.version}`;
  document.dispatchEvent(new Event('data'));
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
  document.dispatchEvent(new Event('language'));
}

/** The language chosen before, else the one of the browser, else Ukrainian. */
function firstLanguage() {
  const wanted = [localStorage.getItem(LANGUAGE_KEY), navigator.language.slice(0, 2)];
  return wanted.find((language) => language in TEXTS) || 'uk';
}

byId('language').addEventListener('change', (event) => setLanguage(event.target.value));
// After history.js, which draws a part of the page.
document.addEventListener('DOMContentLoaded', () => {
  setLanguage(firstLanguage());
  refresh();
});
