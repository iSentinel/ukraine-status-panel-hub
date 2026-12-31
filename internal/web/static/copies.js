// The part "Settings copies": the saved settings of every panel as files.
'use strict';

const COPIES_MS = 300000; // the Hub makes a copy at most once a day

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

/** The links to some copies, each a file to save. */
function copyLinks(panel, copies) {
  const list = element('ul');
  for (const copy of copies) {
    const link = element('a', '', moment(copy.time));
    link.href = `api/settings/${copy.id}?${new URLSearchParams({ panel: panel.name })}`;
    link.download = '';
    const line = element('li');
    line.append(link);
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
  const last = panel.settings;
  if (last?.reason) made.append(element('p', 'warn', texts.copyReasons[last.reason] || texts[last.reason]));
  if (last) made.append(table([[texts.lastCheck, moment(last.time)]]));
  return made;
}

document.addEventListener('part', readCopies);
document.addEventListener('language', readCopies);
setInterval(readCopies, COPIES_MS);
