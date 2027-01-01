// The part "Network health": how every panel is connected and what went wrong.
'use strict';

const NETWORK_MS = 60000; // the Hub asks the panels once a minute
const MAX_LINES = 200; // drawn at a time
const SLOW_MS = 2000; // an answer of a panel usually takes less than half a second

let incidents; // the last answer, the newest first, or null when there was none
let networkAsked = 0; // the number of the last request; older answers are dropped

/** A short time such as "7 s", a long one as everywhere on the page. */
const briefly = (seconds) => (seconds < 120 ? `${Math.max(1, Math.round(seconds))} ${texts.network.seconds}` : duration(seconds));

/** How often something of these kinds happened to a panel, and how long it was in all. */
function sumOf(panel, kinds) {
  const those = incidents.filter((one) => one.panel === panel.name && kinds.includes(one.kind));
  const times = those.reduce((sum, one) => sum + (one.count || 1), 0);
  const seconds = those.reduce((sum, one) => sum + (one.seconds || 0), 0);
  return [times ? `${times}${seconds ? ` (${briefly(seconds)})` : ''}` : '0', times ? 'warn' : ''];
}

/** What a panel says about its connection now. Unknown values have no line. */
function linkRows({ rssi, answerMs, miniAlertGoodAgeSec: age, miniAlertChecks: checks, miniAlertGoodChecks: good }) {
  const words = texts.network;
  return [
    typeof rssi === 'number' && [texts.signal, `${rssi} dBm`, rssi < WEAK_SIGNAL ? 'warn' : ''],
    answerMs > 0 && [words.answer, `${answerMs} ${words.ms}`, answerMs > SLOW_MS ? 'warn' : ''],
    typeof age === 'number' && [words.goodAge, briefly(age)],
    checks > 0 && typeof good === 'number' && [words.badChecks, words.of(checks - good, checks)],
  ].filter(Boolean);
}

/** The card of one panel. */
function networkCard(panel) {
  const words = texts.network;
  const made = element('article', `card ${panel.reason || lost ? 'old' : ''}`.trim());
  const top = element('div', 'top');
  const [state, look] = stateOf(panel);
  top.append(element('h3', '', panel.name), element('span', `state ${look}`, state));
  const sums = incidents ? [[words.wifi, ...sumOf(panel, ['wifi'])], [words.checks, ...sumOf(panel, ['checks', 'memory'])], [words.silent, ...sumOf(panel, ['silent'])]] : [];
  made.append(top, table([...(panel.status ? linkRows(panel.status) : []), ...sums]));
  return made;
}

/** What happened, in words. */
function incidentText({ kind, count, detail }) {
  const words = texts.network;
  if (count) return words.unlisted(count);
  const why = { silent: texts[detail], restart: texts.restarts[detail] }[kind];
  return words.kinds[kind] + (why && detail !== 'no-answer' ? `: ${why}` : '');
}

/** One line of the list: the facts, and below them the likely cause. */
function incidentLine(one) {
  const line = element('li');
  line.append(element('time', '', moment(one.time)), element('strong', '', one.panel), ` ${incidentText(one)}`);
  if (one.seconds) line.append(`, ${briefly(one.seconds)}`);
  if (one.cause) line.append(element('div', 'address', `${texts.network.cause}: ${texts.network.causes[one.cause] || one.cause}`));
  return line;
}

/** Draws the cards and the list. */
function drawNetwork() {
  if (byId('network').hidden || !data) return;
  const words = texts.network;
  const panels = lost ? data.panels.map(withoutHub) : data.panels;
  const chosen = byId('networkPanel').value;
  byId('networkDays').ariaLabel = texts.period;
  byId('networkPanel').ariaLabel = texts.panel;
  byId('networkCards').replaceChildren(...panels.map(networkCard));
  const shown = (incidents || []).filter((one) => !chosen || one.panel === chosen);
  const lines = shown.slice(0, MAX_LINES).map(incidentLine);
  if (incidents === null) lines.push(element('li', '', words.notRead));
  else if (incidents && !shown.length) lines.push(element('li', '', words.none));
  else if (shown.length > MAX_LINES) lines.push(element('li', '', words.more(shown.length - MAX_LINES)));
  byId('networkLines').replaceChildren(...lines);
}

/** Asks the Hub what went wrong in the chosen time. */
async function readNetwork() {
  if (byId('network').hidden) return;
  const number = ++networkAsked;
  let answer = null;
  try {
    const reply = await fetch(`api/network?days=${byId('networkDays').value}`, { signal: AbortSignal.timeout(TIMEOUT_MS) });
    if (!reply.ok) throw new Error(`HTTP ${reply.status}`);
    answer = (await reply.json()).incidents;
  } catch (error) {
    console.warn('The network part was not read:', error);
  }
  if (number !== networkAsked) return;
  incidents = answer;
  drawNetwork();
}

/** Puts the panels into the list to choose from, after "all panels". */
function nameNetworkPanels() {
  const list = byId('networkPanel');
  const chosen = list.value;
  const names = data ? data.panels.map((panel) => panel.name) : [];
  list.replaceChildren(new Option(texts.network.all, ''), ...names.map((name) => new Option(name, name)));
  list.value = names.includes(chosen) ? chosen : '';
}

byId('networkDays').addEventListener('change', readNetwork);
byId('networkPanel').addEventListener('change', drawNetwork);
document.addEventListener('part', readNetwork);
document.addEventListener('panels', () => { nameNetworkPanels(); readNetwork(); }); // also right after the page was opened here
document.addEventListener('data', drawNetwork);
document.addEventListener('language', () => { nameNetworkPanels(); drawNetwork(); });
setInterval(readNetwork, NETWORK_MS);
