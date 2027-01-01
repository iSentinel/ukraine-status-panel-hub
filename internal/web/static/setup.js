// The part "Setup": the panels, groups, calendars, sources, rules and messages of the Hub.
// The form changes the object `draft`; "Save" sends it to the Hub.
'use strict';

const FIND_MS = 20000; // the Hub asks the whole home network, or a server in the internet
const ABOUT = ['offline', 'restart', 'urgent', 'mains', 'plan']; // what a message to the phone can be about
const CONDITIONS = ['below', 'above', 'is']; // of a rule
const MAX_ENTITIES = 4; // values on the screen of a panel
const NAME = '[a-z0-9\\-]{1,20}'; // of a calendar or a source, as in the Hub

const hubAddress = { host: /^[0-9.]+$/.test(location.hostname) ? location.hostname : '', port: Number(location.port) || 80 }; // as the panels see the Hub
let draft = null; // the setup in the form, or nothing before it is read

/** Turns the answer of the Hub into the draft: names of panels become the panels themselves. */
function makeDraft({ file, known, revision }) {
  const panels = file.panels || [];
  const byName = (name) => panels.find((panel) => panel.name === name);
  const sources = Object.entries(file.sources || {}).map(([name, source]) => ({
    ...source, name, shownOn: new Set(panels.filter((panel) => file.show?.[panel.name]?.includes(name))),
  }));
  const made = {
    panels, sources, known, revision,
    groups: (file.groups || []).map((group) => ({ ...group, main: byName(group.main), others: new Set(group.others.map(byName)) })),
    calendars: Object.entries(file.calendars || {}).map(([name, calendar]) => ({
      name, link: '', remind: calendar.remind, panels: new Set(calendar.panels.map(byName)),
    })),
    rules: (file.rules || []).map(makeRule(byName)),
    language: file.language, timezone: file.timezone, settingsCopies: Boolean(file.settingsCopies), proxmox: '', homeAssistant: '', values: '',
    telegram: file.notify?.telegramChat ? { chat: file.notify.telegramChat, token: '' } : null,
    ntfy: file.notify?.ntfy ? { address: '' } : null,
    about: new Set(file.notify?.about || ABOUT),
    shareData: Boolean(file.shareData), alertServer: Boolean(file.alertServer), alertsInUa: '',
  };
  for (const rule of made.rules) rule.source = sources.find((source) => source.name === rule.source);
  return made;
}

/** Turns a rule of the Hub into one of the form: the condition becomes a word and its value. */
const makeRule = (byName) => ({ panels, below, above, is, ...rule }) => {
  const condition = CONDITIONS.find((name) => ({ below, above, is })[name] !== undefined);
  return { ...rule, condition, limit: { below, above, is }[condition], panels: new Set((panels || []).map(byName)) };
};

/** Turns a rule of the form into one for the Hub. */
const ruleOf = ({ source, item, condition, limit, text, panels, phone }) => ({
  source: source?.name, item, [condition]: condition === 'is' ? String(limit) : Number(limit), text, panels: namesOf(panels), phone: Boolean(phone),
});

/** The names of the chosen panels that are still in the list, in its order. */
const namesOf = (chosen) => draft.panels.filter((panel) => chosen.has(panel)).map((panel) => panel.name);

/** Turns the draft into the request for the Hub. */
function makeRequest() {
  const named = (list, value) => Object.fromEntries(list.map((item) => [item.name, value(item)]));
  const file = {
    panels: draft.panels,
    groups: draft.groups.map(({ main, others, screens }) => ({ main: main.name, others: namesOf(others), screens })),
    calendars: named(draft.calendars, ({ panels, remind }) => ({ panels: namesOf(panels), remind })),
    sources: named(draft.sources, ({ name, shownOn, isNew, ...source }) => source),
    rules: draft.rules.map(ruleOf),
    show: named(draft.panels, (panel) => draft.sources.filter((source) => source.shownOn.has(panel)).map((source) => source.name)),
    language: draft.language, timezone: draft.timezone, settingsCopies: draft.settingsCopies, alertServer: draft.alertServer, shareData: draft.shareData,
    notify: { telegramChat: draft.telegram?.chat, ntfy: Boolean(draft.ntfy), about: [...draft.about] },
  };
  const secrets = { calendars: named(draft.calendars, ({ link }) => link), proxmox: draft.proxmox, homeAssistant: draft.homeAssistant, values: draft.values,
    telegram: draft.telegram?.token, ntfy: draft.ntfy?.address, alertsInUa: draft.alertsInUa };
  return { file, secrets, revision: draft.revision };
}

/** A line of the form: its name and the field that changes object[key]. */
function field(label, object, key, rules = {}) {
  const line = element('label', 'field', label);
  const input = Object.assign(element('input'), { value: object[key] ?? '', autocomplete: 'off', ...rules });
  input.addEventListener('input', () => {
    object[key] = rules.type === 'number' ? input.valueAsNumber : input.value.trim();
  });
  line.append(input);
  return line;
}

/** A field for a secret. It never shows the one that the Hub has. */
const secretField = (label, object, key, isKnown, hint = '') => field(label, object, key,
  { type: 'password', autocomplete: 'new-password', placeholder: isKnown ? texts.setup.known : hint, required: !isKnown });

/** A box to tick. */
function tick(label, isOn, change) {
  const line = element('label', 'tick');
  const box = Object.assign(element('input'), { type: 'checkbox', checked: isOn });
  box.addEventListener('change', () => change(box.checked));
  line.append(box, label);
  return line;
}

/** Boxes for all panels; `chosen` is the set of those that are ticked. */
function panelTicks(label, chosen, without) {
  const group = element('fieldset');
  group.append(element('legend', '', label));
  for (const panel of draft.panels.filter((one) => one !== without)) {
    group.append(tick(panel.name || panel.host, chosen.has(panel), (isOn) => (isOn ? chosen.add(panel) : chosen.delete(panel))));
  }
  return group;
}

/** A list to choose from; `choices` are pairs of a value and a text. */
function choice(label, choices, chosen, change) {
  const line = element('label', 'field', label);
  const list = element('select');
  choices.forEach(([value, text], index) => {
    const option = Object.assign(element('option', '', text), { value: index });
    option.selected = value === chosen;
    list.append(option);
  });
  list.addEventListener('change', () => change(choices[list.value][0]));
  line.append(list);
  return line;
}

/** A button that does something and draws the form again. */
function button(text, act, look = '') {
  const made = Object.assign(element('button', look, text), { type: 'button' });
  made.addEventListener('click', async () => { await act(); drawSetup(); });
  return made;
}

/** A card for one item with a button that calls `remove`. */
function itemCard(title, remove, ...lines) {
  const made = element('div', 'card item');
  const top = element('div', 'top');
  top.append(element('h3', '', title), button(texts.setup.remove, remove, 'quiet'));
  made.append(top, ...lines);
  return made;
}

/** Takes an item out of a list. */
const drop = (list, item) => list.splice(list.indexOf(item), 1);

/** One part of the form: a title, a note, the cards and a button for one more. */
function setupPart(title, note, cards, ...buttons) {
  const made = element('section');
  made.append(element('h2', '', title));
  if (note) made.append(element('p', 'address', note));
  const grid = element('div', 'cards items');
  grid.append(...cards);
  const line = element('div', 'filters');
  line.append(...buttons);
  made.append(grid, line);
  return made;
}

/** Removes a panel and everything that cannot be without it. */
function removePanel(panel) {
  drop(draft.panels, panel);
  draft.groups = draft.groups.filter((group) => group.main !== panel);
  for (const { others } of draft.groups) others.delete(panel);
}

function panelsPart() {
  const words = texts.setup;
  const cards = draft.panels.map((panel) => {
    const name = field(words.name, panel, 'name', { required: true, maxLength: 40 });
    name.addEventListener('change', drawChoices); // the other parts show the name
    return itemCard(panel.name || words.newPanel, () => removePanel(panel), name,
      field(words.address, panel, 'host', { required: true, placeholder: '192.168.1.50', pattern: '[a-zA-Z0-9.\\-]+(:[0-9]{1,5})?' }));
  });
  return setupPart(texts.panelsTitle, words.panelsNote, cards,
    button(words.find, findPanels), button(words.addPanel, () => draft.panels.push({ name: '', host: '' })));
}

function groupsPart() {
  const words = texts.setup;
  const cards = draft.groups.map((group, index) => itemCard(`${words.group} ${index + 1}`, () => drop(draft.groups, group),
    choice(words.main, draft.panels.map((panel) => [panel, panel.name]), group.main, (panel) => { group.main = panel; group.others.delete(panel); drawSetup(); }),
    panelTicks(words.others, group.others, group.main),
    tick(words.sameScreens, group.screens, (isOn) => { group.screens = isOn; })));
  const add = button(words.addGroup, () => draft.groups.push({ main: draft.panels[0], others: new Set(), screens: true }));
  add.disabled = draft.panels.length < 2;
  return setupPart(words.groups, words.groupsNote, cards, add);
}

function calendarsPart() {
  const words = texts.setup;
  const cards = draft.calendars.map((calendar) => itemCard(calendar.name || words.newCalendar, () => drop(draft.calendars, calendar),
    field(words.shortName, calendar, 'name', { required: true, pattern: NAME, readOnly: !calendar.isNew }),
    secretField(words.link, calendar, 'link', !calendar.isNew && draft.known.calendars[calendar.name]),
    field(words.remind, calendar, 'remind', { type: 'number', min: -1, max: 10080, required: true }),
    panelTicks(words.shownOn, calendar.panels)));
  return setupPart(texts.calendarsTab, words.calendarsNote, cards,
    button(words.addCalendar, () => draft.calendars.push({ name: '', link: '', remind: 30, isNew: true, panels: new Set(draft.panels) })));
}

/** The fields for the entities of Home Assistant, each with a name of its own. */
function entityFields(source) {
  const words = texts.setup;
  source.entities ??= [{ id: '', name: '' }];
  const fields = source.entities.flatMap((entity) => [
    field(words.entity, entity, 'id', { required: true, placeholder: 'sensor.temperature', pattern: '[a-z0-9_]+\\.[a-z0-9_]+' }),
    field(words.entityName, entity, 'name', { maxLength: 24 }),
  ]);
  const line = element('div', 'filters');
  if (source.entities.length < MAX_ENTITIES) line.append(button(words.addEntity, () => source.entities.push({ id: '', name: '' })));
  if (source.entities.length > 1) line.append(button(words.removeEntity, () => source.entities.pop()));
  return [...fields, line];
}

/** The fields that a source of this type needs. */
function sourceFields(source) {
  const words = texts.setup;
  const title = field(words.screenTitle, source, 'title', { maxLength: 32 });
  if (source.type === 'nut') {
    return [title, field(words.address, source, 'address', { required: true, placeholder: '192.168.1.5:3493' }),
      field(words.ups, source, 'ups', { required: true, placeholder: 'ups' })];
  }
  if (source.type === 'proxmox') {
    return [title, field(words.address, source, 'url', { required: true, placeholder: 'https://192.168.1.5:8006', pattern: 'https://.+' }),
      secretField(words.token, draft, 'proxmox', draft.known.proxmox),
      field(words.ca, source, 'ca', { placeholder: '/etc/usp-hub/pve-root-ca.pem' })];
  }
  if (source.type === 'homeassistant') {
    return [title, field(words.address, source, 'url', { required: true, placeholder: 'http://192.168.1.5:8123', pattern: 'https?://.+' }),
      secretField(words.homeToken, draft, 'homeAssistant', draft.known.homeAssistant), ...entityFields(source)];
  }
  const key = secretField(words.key, draft, 'values', draft.known.values);
  key.querySelector('input').minLength = 16;
  return [key];
}

/** Another type of a source: the fields of the old one would be refused. */
function changeType(source, type) {
  for (const name of ['address', 'ups', 'url', 'ca', 'entities']) delete source[name];
  source.type = type;
  drawSetup();
}

/** Removes a source and the rules about it. */
function removeSource(source) {
  drop(draft.sources, source);
  draft.rules = draft.rules.filter((rule) => rule.source !== source);
}

function sourcesPart() {
  const words = texts.setup;
  const cards = draft.sources.map((source) => itemCard(source.name || words.newSource, () => removeSource(source),
    field(words.shortName, source, 'name', { required: true, pattern: NAME, readOnly: !source.isNew }),
    choice(words.type, Object.entries(words.types), source.type, (type) => changeType(source, type)),
    ...sourceFields(source), panelTicks(words.shownOn, source.shownOn)));
  return setupPart(texts.valuesTab, words.sourcesNote, cards,
    button(words.addSource, () => draft.sources.push({ name: '', type: 'nut', isNew: true, shownOn: new Set() })));
}

/** The values of a source to choose from: [name for the rule, words]. The value of the rule is always there. */
function itemChoices(rule) {
  const choices = rule.source?.type === 'homeassistant' ? entityChoices(rule.source) : nameChoices(rule.source);
  if (rule.item && !choices.some(([name]) => name === rule.item)) choices.push([rule.item, rule.item]);
  return choices;
}

/** Entities go by their id: two can have the same caption. */
function entityChoices({ entities = [] }) {
  return entities.filter(({ id }) => id).map(({ id, name }) => [id, name ? `${name} (${id})` : id]);
}

/** Other values go by the name on the screen. One that is there twice does not say which value is meant. */
function nameChoices(source) {
  const screen = data.sources.find(({ name }) => name === source?.name)?.screen;
  const names = (screen?.items || []).map((item) => item.name);
  return names.filter((name) => names.indexOf(name) === names.lastIndexOf(name)).map((name) => [name, name]);
}

/** A name for the values to choose from, or a field to type it before the source has any. */
function itemField(rule) {
  const words = texts.setup;
  const choices = itemChoices(rule);
  if (!choices.length) return field(words.item, rule, 'item', { required: true, maxLength: 24 });
  rule.item ||= choices[0][0];
  return choice(words.item, choices, rule.item, (item) => { rule.item = item; });
}

/** The card of one rule. */
function ruleCard(rule, index) {
  const words = texts.setup;
  const limit = rule.condition === 'is' ? { required: true, maxLength: 16 } : { required: true, type: 'number', step: 'any' };
  return itemCard(`${words.rule} ${index + 1}`, () => drop(draft.rules, rule),
    choice(words.source, draft.sources.map((source) => [source, source.name || words.newSource]), rule.source, (source) => { rule.source = source; rule.item = ''; drawSetup(); }),
    itemField(rule),
    choice(words.condition, CONDITIONS.map((name) => [name, words.conditions[name]]), rule.condition, (name) => { rule.condition = name; rule.limit = ''; drawSetup(); }),
    field(words.limit, rule, 'limit', limit),
    field(words.ruleText, rule, 'text', { maxLength: 96, placeholder: words.ruleTextEmpty }),
    panelTicks(words.ruleShow, rule.panels), tick(words.rulePhone, Boolean(rule.phone), (isOn) => { rule.phone = isOn; }));
}

function rulesPart() {
  const words = texts.setup;
  const add = button(words.addRule, () => draft.rules.push({ source: draft.sources[0], item: '', condition: 'below', limit: '', text: '', panels: new Set(draft.panels) }));
  add.disabled = !draft.sources.length;
  return setupPart(words.rules, words.rulesNote, draft.rules.map(ruleCard), add);
}

/** Puts a chat into the form. Saving is another step. */
function takeChat({ id, name }) {
  Object.assign(draft.telegram, { chat: id, found: [] });
  setupNote(texts.setup.chatFound(name));
}

/** Finds who has written to the bot. Of several chats the owner chooses one. */
async function findChat() {
  try {
    const found = await askSetup('api/phone/chats', 'POST', { token: draft.telegram.token }, FIND_MS);
    if (found.length === 1) return takeChat(found[0]);
    draft.telegram.found = found.reverse(); // who wrote last comes first
    setupNote(found.length ? texts.setup.chooseChat : texts.setup.noChat);
  } catch (error) {
    setupNote(error.message, 'bad');
  }
}

/** Sends a message with the setup that the Hub has now. */
async function testPhone() {
  try {
    await askSetup('api/phone/test', 'POST', null, FIND_MS);
    setupNote(texts.setup.testSent, 'good');
  } catch (error) {
    setupNote(`${texts.setup.testFailed} ${error.message}`, 'bad');
  }
}

/** The card of the Telegram bot. */
const telegramCard = (words) => itemCard('Telegram', () => { draft.telegram = null; },
  secretField(words.botToken, draft.telegram, 'token', draft.known.telegram),
  field(words.chat, draft.telegram, 'chat', { required: true, pattern: '-?[0-9]{1,20}|@[A-Za-z0-9_]{5,32}' }),
  button(words.findChat, findChat),
  ...(draft.telegram.found || []).map((chat) => button(`${chat.name} (${chat.id})`, () => takeChat(chat), 'quiet')));

/** The card of the ntfy topic. */
const ntfyCard = (words) => itemCard('ntfy', () => { draft.ntfy = null; },
  secretField(words.topic, draft.ntfy, 'address', draft.known.ntfy, 'https://ntfy.sh/…'));

/** The card with what the messages are about. */
function aboutCard(words) {
  const made = element('div', 'card item');
  made.append(element('h3', '', words.about));
  for (const about of ABOUT) {
    made.append(tick(words.abouts[about], draft.about.has(about), (isOn) => (isOn ? draft.about.add(about) : draft.about.delete(about))));
  }
  return made;
}

function phonePart() {
  const words = texts.setup;
  const cards = [];
  if (draft.telegram) cards.push(telegramCard(words));
  if (draft.ntfy) cards.push(ntfyCard(words));
  if (cards.length) cards.push(aboutCard(words));
  const telegram = button(words.addTelegram, () => { draft.telegram = { chat: '', token: '' }; });
  const ntfy = button(words.addNtfy, () => { draft.ntfy = { address: '' }; });
  telegram.disabled = Boolean(draft.telegram);
  ntfy.disabled = Boolean(draft.ntfy);
  const test = button(words.test, testPhone);
  test.disabled = !(draft.known.telegram || draft.known.ntfy);
  return setupPart(words.phone, words.phoneNote, cards, telegram, ntfy, test);
}

/** What the alert server does now: its services and the connected panels. */
function alertState() {
  const words = texts.setup;
  if (!data.alerts) return words.alertsOff;
  const services = data.alerts.services.map(({ name, fresh }) => `${name}: ${fresh ? texts.freshValues : texts.oldValues}`);
  const names = data.alerts.panels.map((host) => data.panels.find((panel) => panel.host.split(':')[0] === host)?.name || host);
  return `${services.join(', ')}. ${words.alertsFor}: ${names.join(', ') || '–'}`;
}

/** What the Hub loads for the panels now. */
function sharedState() {
  if (!data.shared) return texts.setup.alertsOff;
  return data.shared.map(({ name, answers, fresh }) => `${name}: ${texts.freshOf(fresh, answers)}`).join(', ') || texts.setup.notAsked;
}

/** Tells all panels to use this Hub and says which ones did not take it. */
async function connectPanels() {
  setupNote(texts.setup.connecting);
  try {
    const all = await askSetup('api/connect', 'POST', hubAddress, FIND_MS);
    const failed = all.filter(({ reason }) => reason).map(({ panel, reason }) => `${panel}: ${texts.setup.connectReasons[reason] || texts[reason] || reason}`);
    setupNote(failed.length ? failed.join(' ') : texts.setup.connected, failed.length ? 'bad' : 'good');
  } catch (error) {
    setupNote(`${texts.setup.notConnected} ${error.message}`, 'bad');
  }
}

/** What the Hub does for the panels besides its own page. */
function servicePart() {
  const words = texts.setup;
  const alerts = element('div', 'card item');
  const token = field(words.alertsToken, draft, 'alertsInUa', { type: 'password', autocomplete: 'new-password', placeholder: draft.known.alertsInUa ? words.known : words.optional });
  alerts.append(element('h3', '', words.alertServer), tick(words.alertServerOn, draft.alertServer, (isOn) => { draft.alertServer = isOn; }),
    token, element('p', 'address', alertState()));
  const shared = element('div', 'card item');
  shared.append(element('h3', '', words.shared), tick(words.sharedOn, draft.shareData, (isOn) => { draft.shareData = isOn; }),
    element('p', 'address', sharedState()));
  const link = element('div', 'card item');
  const connect = button(words.connect, connectPanels);
  connect.disabled = !(data.alerts || data.shared);
  link.append(element('h3', '', words.connectTitle), field(words.hubAddress, hubAddress, 'host', { placeholder: '192.168.1.10' }),
    element('p', 'address', words.connectNote), connect);
  return setupPart(words.service, words.serviceNote, [shared, alerts, link]);
}

function otherPart() {
  const words = texts.setup;
  const languages = [...byId('language').options].map((option) => [option.value, option.textContent]);
  const made = element('div', 'card item');
  made.append(choice(words.language, languages, draft.language, (language) => { draft.language = language; }),
    field(words.timezone, draft, 'timezone', { required: true, placeholder: 'Europe/Kyiv' }),
    tick(words.copies, draft.settingsCopies, (isOn) => { draft.settingsCopies = isOn; }));
  return setupPart(words.other, '', [made]);
}

/** Draws the parts that offer the panels to choose from. */
function drawChoices() {
  byId('setupChoices').replaceChildren(groupsPart(), calendarsPart(), sourcesPart(), rulesPart());
}

/** Draws the form from the draft. */
function drawSetup() {
  if (!draft) return;
  byId('setupPanels').replaceChildren(panelsPart());
  drawChoices();
  byId('setupOther').replaceChildren(phonePart(), servicePart(), otherPart());
}

/** Says what happens with the setup. */
function setupNote(text, look = '') {
  byId('setupNote').className = look;
  byId('setupNote').textContent = text;
}

/** Asks the Hub; an answer that is not good becomes an error with its words. */
async function askSetup(address, method, body, wait = TIMEOUT_MS) {
  const headers = body ? { 'Content-Type': 'application/json' } : {};
  const reply = await fetch(address, { method, headers, body: body && JSON.stringify(body), signal: AbortSignal.timeout(wait) });
  if (!reply.ok) throw new Error((await reply.text()).trim(), { cause: reply.status });
  return reply.status === 204 ? null : reply.json();
}

/** Adds the panels that the Hub finds in the home network. */
async function findPanels() {
  setupNote(texts.setup.searching);
  try {
    const found = await askSetup('api/find', 'POST', null, FIND_MS);
    const fresh = found.filter(({ host }) => !draft.panels.some((panel) => panel.host === host));
    for (const { host, name } of fresh) {
      const isTaken = draft.panels.some((panel) => panel.name === name);
      draft.panels.push({ name: name && !isTaken ? name.slice(0, 40) : host, host });
    }
    setupNote(texts.setup.found(fresh.length));
  } catch (error) {
    setupNote(`${texts.setup.notFound} ${error.message}`, 'bad');
  }
}

/** Reads the setup once, when its part is opened. */
async function readSetup() {
  if (byId('setup').hidden || !data) return;
  byId('setupOff').hidden = data.setup;
  byId('setupForm').hidden = !data.setup;
  if (!data.setup || draft) return;
  try {
    draft = makeDraft(await askSetup('api/setup', 'GET'));
    drawSetup();
  } catch (error) {
    setupNote(`${texts.lost} ${error.message}`, 'bad');
  }
}

/** Waits until the Hub runs with the new setup and reads it. */
async function readNewSetup() {
  for (let attempt = 0; attempt < 10; attempt += 1) {
    await new Promise((resolve) => { setTimeout(resolve, 1000); });
    try {
      draft = makeDraft(await askSetup('api/setup', 'GET'));
      return;
    } catch (error) {
      console.info('The Hub is starting again:', error);
    }
  }
  throw new Error(texts.lost);
}

/** Sends the draft to the Hub. */
async function saveSetup(event) {
  event.preventDefault();
  byId('setupSave').disabled = true;
  setupNote(texts.setup.saving);
  try {
    await askSetup('api/setup', 'PUT', makeRequest());
    await readNewSetup();
    drawSetup();
    setupNote(texts.setup.saved, 'good');
  } catch (error) {
    setupNote(error.cause === 409 ? texts.setup.changed : `${texts.setup.notSaved} ${error.message}`, 'bad');
  }
  byId('setupSave').disabled = false;
}

byId('setupForm').addEventListener('submit', saveSetup);
document.addEventListener('part', readSetup);
document.addEventListener('data', readSetup);
document.addEventListener('language', drawSetup);
