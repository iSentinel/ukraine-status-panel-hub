// The part "Settings copies": the saved settings of every panel as files.
'use strict';

const COPIES_MS = 300000; // the Hub makes a copy at most once a day
const RESTORE_MS = 50000; // longer than restoreTime of the Hub

const UNSURE = 'unsure'; // the cause of an error after which nobody knows whether the panel has the settings

let copiesAsked = 0; // the number of the last request; older answers are dropped

/** Asks the Hub for the copies of one panel, the newest first. */
async function copiesOf(panel) {
  const query = new URLSearchParams({ panel });
  const reply = await fetch(`api/settings?${query}`, { signal: AbortSignal.timeout(TIMEOUT_MS) });
  if (!reply.ok) throw new Error(`HTTP ${reply.status}`);
  return reply.json();
}

/** Reads the copies of all panels and draws them. */
async function readCopies() {
  if (byId('copies').hidden || !data) return;
  const number = ++copiesAsked;
  const { panels } = data;
  let cards = [];
  try {
    const all = await Promise.all(panels.map((panel) => copiesOf(panel.name)));
    cards = panels.map((panel, index) => copiesCard(panel, all[index]));
  } catch (error) {
    console.warn('The copies were not read:', error);
  }
  if (number !== copiesAsked) return;
  byId('copiesLost').hidden = cards.length > 0;
  byId('copyCards').replaceChildren(...cards);
}

/** Says what happens with a copy. */
function copyNote(text, look = '') {
  byId('copyNote').className = look;
  byId('copyNote').textContent = text;
}

/** Does one step after another with the buttons of this part switched off. */
async function withCopies(steps) {
  const buttons = byId('copyCards').querySelectorAll('button');
  buttons.forEach((one) => { one.disabled = true; });
  try {
    await steps();
  } catch (error) {
    copyNote(isUnsure(error) ? texts.restore.unsure : `${texts.restore.failed} ${error.message}`, 'bad');
  }
  buttons.forEach((one) => { one.disabled = false; });
}

/** Says whether the settings may have arrived although there is no good answer. */
const isUnsure = (error) => error.cause === UNSURE;

/** Asks the Hub to send a copy to its panel, or to a new one at `host`. It never asks twice. */
async function sendCopy(panel, copy, host = '') {
  try {
    await askSetup(`api/settings/${copy.id}/restore`, 'POST', { panel: panel.name, host }, RESTORE_MS);
  } catch (error) {
    // Without an HTTP code the answer of the Hub itself was lost.
    if (!error.cause || error.cause === 504) throw new Error(error.message, { cause: UNSURE });
    throw error;
  }
}

/** Gives a new panel the place of an old one in the setup of the Hub. */
async function takePlace(panel, host) {
  try {
    const { file, revision } = await askSetup('api/setup', 'GET');
    Object.assign(file.panels.find((one) => one.name === panel.name), { host, user: '' });
    await askSetup('api/setup', 'PUT', { file, secrets: {}, revision });
  } catch (error) {
    throw new Error(`${texts.restore.noPlace(host)} ${error.message}`, { cause: error.cause });
  }
}

/** Puts a copy back on its panel. */
function restoreCopy(panel, copy) {
  if (!confirm(texts.restore.ask(panel.name, moment(copy.time)))) return;
  withCopies(async () => {
    copyNote(texts.restore.sending);
    await sendCopy(panel, copy);
    copyNote(texts.restore.done, 'good');
  });
}

/** Gives a new panel the settings and the place of an old one. */
function replacePanel(panel, copy, found) {
  if (!confirm(texts.restore.askNew(panel.name, found.name || found.host))) return;
  withCopies(async () => {
    copyNote(texts.restore.sending);
    await sendCopy(panel, copy, found.host);
    // Only now: the main panel of a group must not share the settings of a new one.
    await takePlace(panel, found.host);
    draft = null; // the form of the setup reads the new address
    readCopies();
    copyNote(texts.restore.replaced, 'good');
  });
}

/** Looks for new panels and offers them in place of an old one. */
function findReplacement(panel, copy, box) {
  withCopies(async () => {
    copyNote(texts.setup.searching);
    const found = await askSetup('api/find', 'POST', null, FIND_MS);
    copyNote(found.length ? texts.restore.choose : texts.restore.noNew);
    if (!found.length) return;
    box.classList.add('choice');
    box.replaceChildren(...found.map((one) => copyButton(`${one.name} ${one.host}`.trim(), () => replacePanel(panel, copy, one))));
  });
}

/** A small button. */
function copyButton(text, act) {
  const made = Object.assign(element('button', 'small', text), { type: 'button' });
  made.addEventListener('click', act);
  return made;
}

/** The links to some copies, each a file to save, with a button to put it back. */
function copyLinks(panel, copies) {
  const list = element('ul');
  for (const copy of copies) {
    const link = element('a', '', moment(copy.time));
    link.href = `api/settings/${copy.id}?${new URLSearchParams({ panel: panel.name })}`;
    link.download = '';
    const line = element('li');
    line.append(link, copyButton(texts.restore.button, () => restoreCopy(panel, copy)));
    list.append(line);
  }
  return list;
}

/** The card of one panel: the newest copy, the older ones, the last check. */
function copiesCard(panel, copies) {
  const made = element('article', 'card');
  made.append(element('h3', '', panel.name));
  if (copies.length) made.append(copyLinks(panel, copies.slice(0, 1)));
  else made.append(element('p', 'address', texts.noCopies));
  if (copies.length > 1) {
    const older = element('details');
    older.append(element('summary', '', `${texts.olderCopies}: ${copies.length - 1}`), copyLinks(panel, copies.slice(1)));
    made.append(older);
  }
  if (copies.length && data.setup) {
    const box = element('div', 'filters');
    box.append(copyButton(texts.restore.replace, () => findReplacement(panel, copies[0], box)));
    made.append(box);
  }
  const last = panel.settings;
  if (last?.reason) made.append(element('p', 'warn', texts.copyReasons[last.reason] || texts[last.reason]));
  if (last) made.append(table([[texts.lastCheck, moment(last.time)]]));
  return made;
}

document.addEventListener('part', readCopies);
document.addEventListener('language', readCopies);
setInterval(() => {
  // Buttons at work and a list of new panels must not vanish under the pointer.
  if (!byId('copyCards').querySelector('button:disabled, .choice')) readCopies();
}, COPIES_MS);
