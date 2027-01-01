// Checks the page of the Hub in a real browser with made-up panels.
// Run: node tests/page.cjs   (needs Playwright with Chromium)
'use strict';
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { chromium } = require('playwright');

const STATIC = path.join(__dirname, '../internal/web/static');
const TYPES = { '.html': 'text/html', '.js': 'text/javascript', '.css': 'text/css', '.svg': 'image/svg+xml' };
const EVIL = '<img src=x onerror="window.hacked=1">';

const status = {
  variant: 'esp8266', version: '0.6.2', build: '1a2b3c4d5e6f7a8b', hostname: 'usp', uptime: 273900,
  miniRestart: 'crash', miniAlert: 'active', miniUpdate: '0.7.0', miniUpdateError: '', rssi: -85,
  answerMs: 83, miniAlertGoodAgeSec: 12, miniAlertChecks: 1200, miniAlertGoodChecks: 1195, heap: 31000, lowHeap: 6584, miniFails: { fuel: 4 }, miniPauses: { fuel: 60 },
};
const old = { ...status, miniAlert: 'unknown', miniUpdate: null, rssi: null, heap: null, lowHeap: null, miniFails: null, miniPauses: null };
const now = '2026-12-31T12:00:00Z';
const reply = {
  version: 'test', now,
  panels: [
    { name: 'Kitchen', host: '192.168.1.50', state: 'online', reason: '', seen: now, status, shown: { source: 'limits', reason: 'off' }, settings: { time: now, reason: '' }, calendar: { count: 5, reason: '' }, together: { main: 'Kitchen', reason: '', refused: null, absent: null } },
    { name: EVIL, host: '192.168.1.51', state: 'offline', reason: 'login', seen: now, status: old, settings: { time: now, reason: 'not-written' }, together: { main: 'Kitchen', reason: 'waiting', refused: null, absent: null } },
    { name: 'New', host: '192.168.1.52', state: 'waiting', reason: '', seen: null, status: null },
    { name: 'Missed', host: '192.168.1.53', state: 'online', reason: 'no-answer', seen: now, status: old, shown: { source: 'pve', reason: 'old' }, calendar: { count: 0, reason: 'refused' }, together: { main: 'Kitchen', reason: '', refused: ['miniTheme'], absent: ['voltage'] } },
  ],
  sources: [
    { name: 'limits', seen: now, fresh: true, error: '', screen: { title: EVIL, status: 'On battery', items: [
      { name: 'Claude', v: 42.5, u: '%', d: 0, st: 'warn' }, { name: 'Codex', v: null, u: '%' }, { name: 'Left', v: '1:42', u: 'h', st: 'ok' }, { name: 'Twice', v: 1 }, { name: 'Twice', v: 2 }] } },
    { name: 'pve', seen: null, fresh: false, error: 'no route', screen: null },
  ],
  copies: true,
  setup: true,
  shared: [{ name: 'api.open-meteo.com', answers: 2, fresh: 1 }],
  alerts: { port: '8642', panels: ['192.168.1.50', '192.168.1.99'], services: [{ name: 'siren.pp.ua', fresh: true }, { name: 'dan.org.ua', fresh: false }] },
  calendars: [
    { name: 'home', count: 5, seen: now, error: '' },
    { name: EVIL, count: 0, seen: null, error: 'the calendar answered HTTP 404' },
  ],
  events: [
    { time: now, panel: 'Kitchen', kind: 'restart', detail: 'crash' },
    { time: now, panel: EVIL, kind: 'offline', detail: 'login' },
  ],
};

/** Made-up points; the panel with the name that looks like code has none. */
function graphs(query) {
  const second = Date.parse(now) / 1000;
  const points = [{ t: second - 900, h: 30720, s: -60, n: 5 }, { t: second - 600, n: 5, f: 5 }, { t: second - 300, h: 20480, s: -70, n: 5, f: 1 }];
  return { step: Number(query.get('days')) * 300, points: query.get('panel') === EVIL ? [] : points };
}

/** Made-up troubles: more of them in a week than in a day. */
function incidents(days) {
  const day = [
    { time: now, panel: 'Kitchen', kind: 'wifi', seconds: 7.4, reason: 201, cause: 'not-found' },
    { time: now, panel: EVIL, kind: 'silent', seconds: 300, detail: 'login' },
    { time: now, panel: 'Kitchen', kind: 'wifi', count: 3 },
    { time: now, panel: 'Kitchen', kind: 'restart', detail: 'crash' },
  ];
  return days === '1' ? day : Array.from({ length: 51 }, () => day).flat();
}

/** Made-up days: two in December, one in November. */
function statistics(panel) {
  const day = (d, n, s, k) => ({ d, alert: { n, s, k }, power: { n: 0, s: 0, k: 0 } });
  return { today: '2026-12-31', days: panel === 'Kitchen' ? [day('2026-11-02', 3, 7200, 86400), day('2026-12-30', 2, 5400, 86400), day('2026-12-31', 0, 0, 3600)] : [] };
}

/** Made-up copies: three of the first panel, one of the panel with the odd name. */
const savedCopies = (panel) => ['20261231T100000Z', '20261230T100000Z', '20261201T100000Z']
  .slice(0, { Kitchen: 3, [EVIL]: 1 }[panel] || 0).map((id) => ({ id, time: `2026-12-${id.slice(6, 8)}T10:00:00Z` }));

const setup = {
  file: {
    panels: [{ name: 'Kitchen', host: '192.168.1.50', user: 'me' }, { name: EVIL, host: '192.168.1.51' }, { name: 'New', host: '192.168.1.52' }],
    groups: [{ main: 'Kitchen', others: ['New'], screens: true }],
    sources: { limits: { type: 'values' } }, show: { Kitchen: ['limits'] },
    calendars: { home: { panels: ['Kitchen', 'New'], remind: 30 } },
    language: 'uk', timezone: 'Europe/Kyiv', settingsCopies: true, alertServer: false, shareData: false,
  },
  known: { calendars: { home: true }, proxmox: false, values: true },
  revision: 'r1',
};

/** Answers the requests of the part "Setup" and keeps what the page saves. */
function serveSetup(route, hub) {
  const request = route.request();
  if (request.method() === 'GET') return route.fulfill({ json: setup });
  hub.saved = request.postDataJSON();
  const refusal = hub.refusal || hub.noPlace;
  return route.fulfill(refusal ? { status: 422, body: refusal } : { status: 204 });
}

/** All keys of an object with the keys inside its objects. */
const keys = (object, before = '') => Object.entries(object).flatMap(([key, value]) =>
  (typeof value === 'object' ? keys(value, `${before}${key}.`) : `${before}${key}`)).sort();

/** Every language must have the same texts. */
function checkTexts() {
  const source = fs.readFileSync(path.join(STATIC, 'texts.js'), 'utf8');
  const texts = new Function(`${source}; return TEXTS;`)();
  for (const language of Object.keys(texts)) assert.deepEqual(keys(texts[language]), keys(texts.en), language);
}

/** Answers the requests of the page from the files and the reply above. */
function serve(route, hub) {
  const url = new URL(route.request().url());
  const name = url.pathname;
  if (name === '/api/history') return hub.alive ? route.fulfill({ json: graphs(url.searchParams) }) : route.abort();
  if (name === '/api/settings') return hub.alive ? route.fulfill({ json: savedCopies(url.searchParams.get('panel')) }) : route.abort();
  if (name === '/api/setup') return serveSetup(route, hub);
  if (name === '/api/network') return hub.alive ? route.fulfill({ json: { incidents: incidents(url.searchParams.get('days')) } }) : route.abort();
  if (name === '/api/statistics') return route.fulfill({ json: statistics(url.searchParams.get('panel')) });
  if (name.endsWith('/restore')) {
    hub.restored = [name, route.request().postDataJSON()];
    hub.restores = (hub.restores || 0) + 1;
    if (hub.lost) return hub.lost === 'panel' ? route.fulfill({ status: 504, body: 'no answer' }) : route.abort();
    return route.fulfill(hub.refusal ? { status: 409, body: hub.refusal } : { status: 204 });
  }
  if (name === '/api/phone/chats') return route.fulfill({ json: hub.chats });
  if (name === '/api/phone/test') return route.fulfill({ status: 422, body: 'chat not found' });
  if (name === '/api/connect') {
    hub.connected = route.request().postDataJSON();
    return route.fulfill({ json: [{ panel: 'Kitchen', reason: '' }, { panel: EVIL, reason: 'old-firmware' }, { panel: 'New', reason: 'no-answer' }] });
  }
  if (name === '/api/find') return route.fulfill({ json: [{ host: '192.168.1.60', name: 'Kitchen' }, { host: '192.168.1.61', name: 'usp-pro' }] });
  if (name === '/api/panels') return hub.alive ? route.fulfill({ json: { ...reply, panels: hub.panels } }) : route.abort();
  const file = path.join(STATIC, name === '/' ? 'index.html' : name);
  return route.fulfill({ body: fs.readFileSync(file), contentType: TYPES[path.extname(file)] });
}

/** The cards and events in English. */
async function checkEnglish(page) {
  await page.selectOption('#language', 'en');
  await page.locator('#panels summary').first().click(); // the details of the first panel
  const cards = await page.locator('#panels .card').allInnerTexts();
  assert.equal(cards.length, 4);
  for (const text of ['Online', 'ALERT', '0.7.0', '3 d 4 h', 'program error', '-85 dBm', '30.3 KB', 'fuel prices: 4', 'fuel prices: 60 min']) {
    assert.ok(cards[0].includes(text), `no "${text}" in: ${cards[0]}`);
  }
  assert.ok(cards[1].includes('No answer') && cards[1].includes('password') && cards[1].includes('Alert not known'));
  assert.ok(cards[0].includes('limits: the Home server screen is off'), cards[0]);
  const tiles = await page.locator('.tile').allInnerTexts();
  for (const [index, text] of ['2 of 4 online', 'ALERT', '1 of 2 fresh', 'stopped answering'].entries()) {
    assert.ok(tiles[index].includes(text), `no "${text}" in: ${tiles[index]}`);
  }
  assert.ok(!(await page.locator('#sources').isVisible()), 'the values have a part of their own');
  await page.click('.tile[href="#values"]');
  await page.locator('#sources').waitFor({ state: 'visible' });
  const sources = await page.locator('#sources .card').allInnerTexts();
  for (const text of ['fresh data', 'On battery', '1:42 h', '–']) assert.ok(sources[0].includes(text), sources[0]);
  assert.ok(/4[23] %/.test(sources[0]), sources[0]);
  assert.ok(sources[1].includes('no data yet') && sources[1].includes('no route'));
  assert.ok(!/undefined|null|NaN/.test(cards.join() + sources.join()), cards.join() + sources.join());
  assert.ok(cards[2].includes('First request'));
  assert.ok(cards[3].includes('pve: old data'), cards[3]);
  assert.ok(cards[3].includes('Missed the last request') && !cards[3].includes('ALERT'));
  assert.equal(await page.innerText('#summary'), '2 of 4 online');
  assert.ok(cards[0].includes('main panel of the group'), cards.join());
  assert.ok(cards[1].includes('waiting for the first comparison'), cards[1]);
  for (const text of ['settings as on "Kitchen"', 'does not show: voltage.', 'miniTheme']) assert.ok(cards[3].includes(text), cards[3]);
  assert.ok(/Calendars\s+5/.test(cards[0]) && cards[3].includes('has no calendar events'), cards.join());
  await page.click('nav a[href="#calendars"]');
  await page.locator('#calendars').waitFor({ state: 'visible' });
  const calendars = await page.locator('#calendarCards .card').allInnerTexts();
  assert.ok(calendars[0].includes('fresh data') && /30 days\s+5/.test(calendars[0]), calendars[0]);
  assert.ok(calendars[1].includes('no data yet') && calendars[1].includes('HTTP 404'), calendars[1]);
  await page.click('nav a[href="#events"]');
  await page.locator('#events').waitFor({ state: 'visible' });
  assert.ok((await page.locator('#events li').first().innerText()).includes('stopped answering'), 'the newest event is first');
  await page.click('nav a[href="#state"]');
}

/** The graphs of a panel, the value under the pointer and by the keys, the table. */
async function checkHistory(page) {
  await page.click('nav a[href="#history"]');
  const cards = page.locator('#charts .card');
  await cards.nth(2).waitFor();
  const texts = await cards.allInnerTexts();
  for (const [index, text] of ['20.0 KB', '-70 dBm', '100 %'].entries()) assert.ok(texts[index].includes(`Worst value: ${text}`), texts[index]);
  const line = await cards.first().locator('.line').getAttribute('d');
  assert.equal(line.split('M').length - 1, 2, 'a missing value breaks the line');
  assert.equal(await cards.nth(2).locator('.bar').count(), 2);
  await cards.first().locator('.chart').hover({ position: { x: 5, y: 50 } });
  assert.ok((await page.innerText('.tip')).startsWith('30.0 KB'), 'the nearest value');
  await cards.first().locator('.plot').press('ArrowRight');
  assert.ok((await page.innerText('.tip')).startsWith('20.0 KB'), 'the next known value');
  await cards.first().locator('summary').click();
  await cards.first().locator('td').first().waitFor();
  assert.deepEqual(await cards.first().locator('td:last-child').allInnerTexts(), ['20.0 KB', '–', '30.0 KB']);
  await page.selectOption('#historyPanel', EVIL);
  await page.locator('#historyNote', { hasText: 'No history yet' }).waitFor();
  assert.equal(await cards.count(), 0);
  await page.click('nav a[href="#state"]');
}

/** Network health: the numbers of each panel, the list with causes, the filters. */
async function checkNetwork(page, hub) {
  await page.click('nav a[href="#network"]');
  await page.reload(); // the address of this part can be opened at once
  const lines = page.locator('#networkLines li');
  await lines.nth(3).waitFor();
  const values = await page.locator('#networkCards .card').first().locator('dd').allInnerTexts();
  assert.deepEqual(values, ['-85 dBm', '83 ms', '12 s', '5 of 1200', '4 (7 s)', '0', '0']);
  const text = (index) => lines.nth(index).innerText();
  assert.match(await text(0), /Kitchen had no Wi-Fi, 7 s\s+Likely cause: the panel did not see the network/);
  assert.match(await text(1), /did not answer the Hub: The web password.*, 5 min/);
  assert.match(await text(2), /times: 3, the exact time is not known$/);
  assert.match(await text(3), /Kitchen started again: /);
  await page.selectOption('#networkPanel', EVIL);
  assert.equal(await lines.count(), 1);
  await page.selectOption('#networkPanel', 'New');
  assert.equal(await text(0), 'Nothing went wrong in this time.');
  await page.selectOption('#networkPanel', '');
  await page.selectOption('#networkDays', '7');
  await page.locator('#networkLines li', { hasText: 'and 4 more' }).waitFor();
  assert.equal(await lines.count(), 201);
  hub.alive = false;
  await page.selectOption('#networkDays', '30');
  await page.locator('#networkLines li', { hasText: 'did not give the list' }).waitFor();
  hub.alive = true;
  await page.click('nav a[href="#state"]');
}

/** The days and the months of alerts; nothing is made up for the power. */
async function checkStatistics(page) {
  await page.click('nav a[href="#statistics"]');
  const cards = page.locator('#sums .card');
  await cards.nth(1).waitFor();
  const head = () => cards.first().locator('.address').innerText();
  assert.equal(await head(), 'Times: 2 · Together: 1 h 30 min · On average: 45 min · Known for: 1 d 1 h');
  assert.equal(await cards.nth(1).locator('.address').innerText(), 'no data');
  await cards.first().locator('summary').click();
  const cells = cards.first().locator('td:last-child');
  await cells.first().waitFor();
  assert.deepEqual((await cells.allInnerTexts()).slice(0, 3), ['0 min, Times: 0', '1 h 30 min, Times: 2', '–']);
  assert.equal(await cells.count(), 30);
  await page.selectOption('#statisticsPeriod', 'year');
  assert.ok((await head()).startsWith('Times: 5 · Together: 3 h 30 min'), await head());
  assert.equal(await cards.first().locator('.bar').count(), 2);
  await page.selectOption('#statisticsPanel', EVIL);
  await page.locator('#statisticsNote', { hasText: 'No statistics yet' }).waitFor();
  await page.selectOption('#statisticsPanel', 'Kitchen');
  await page.click('nav a[href="#state"]');
}

/** The copies of the settings: links to the files, a failure, a panel without copies. */
async function checkCopies(page) {
  await page.click('nav a[href="#copies"]');
  const cards = page.locator('#copyCards .card');
  await cards.nth(3).waitFor();
  const texts = await cards.allInnerTexts();
  assert.ok(texts[0].includes('12/31/26') && texts[0].includes('Older copies: 2'), texts[0]);
  assert.ok(texts[1].includes('could not write') && texts[2].includes('No copies yet'), texts.join());
  assert.ok(!/undefined|null|Invalid/.test(texts.join()), texts.join());
  assert.equal(await cards.first().locator('a').count(), 3);
  const link = new URL(await cards.nth(1).locator('a').getAttribute('href'), 'http://hub.local/');
  assert.equal(link.pathname, '/api/settings/20261231T100000Z');
  assert.equal(link.searchParams.get('panel'), EVIL);
  await page.click('nav a[href="#state"]');
}

/** A copy goes back to its panel only after a question, and a new panel takes the place of an old one. */
async function checkRestore(page, hub) {
  await page.click('nav a[href="#copies"]');
  const card = page.locator('#copyCards .card').first();
  const note = (text) => page.locator('#copyNote', { hasText: text }).waitFor();
  page.once('dialog', (dialog) => dialog.dismiss());
  await card.getByRole('button', { name: 'Put back' }).first().click();
  assert.equal(hub.restored, undefined, 'the owner said no');
  page.on('dialog', (dialog) => dialog.accept());
  hub.refusal = 'there is an air alert now';
  await card.getByRole('button', { name: 'Put back' }).first().click();
  await note(hub.refusal);
  hub.refusal = '';
  for (hub.lost of ['panel', 'hub']) { // whose answer does not arrive
    hub.restores = 0;
    await card.getByRole('button', { name: 'Put back' }).first().click();
    await note('did not confirm the settings');
    assert.equal(hub.restores, 1, 'the settings are never sent again by themselves');
  }
  hub.lost = '';
  await card.getByRole('button', { name: 'Put back' }).first().click();
  await note('Done, the panel starts again');
  assert.deepEqual(hub.restored, ['/api/settings/20261231T100000Z/restore', { panel: 'Kitchen', host: '' }]);

  await card.getByRole('button', { name: 'Replace with a new panel' }).click();
  const fresh = card.getByRole('button', { name: 'usp-pro 192.168.1.61' });
  hub.noPlace = 'the setup was changed';
  await fresh.click();
  await note('Enter its address 192.168.1.61 in Setup');
  hub.noPlace = '';
  await fresh.click();
  await note('the new panel has the settings');
  assert.deepEqual(hub.restored[1], { panel: 'Kitchen', host: '192.168.1.61' });
  const panels = setup.file.panels.map((panel) => (panel.name === 'Kitchen' ? { ...panel, host: '192.168.1.61', user: '' } : panel));
  assert.deepEqual(hub.saved, { file: { ...setup.file, panels }, secrets: {}, revision: 'r1' });
  await page.click('nav a[href="#state"]');
}

/** The form of the setup: nothing changes by itself, every part arrives at the Hub. */
async function checkSetup(page, hub) {
  await page.click('nav a[href="#setup"]');
  const panels = page.locator('#setupPanels .item');
  await panels.nth(2).waitFor();
  const save = async () => {
    hub.saved = null;
    await page.click('#setupSave');
  };
  await save();
  await page.clock.runFor(1500);
  await page.locator('#setupNote', { hasText: 'Saved' }).waitFor();
  const plain = { ...setup.file, show: { Kitchen: ['limits'], [EVIL]: [], New: [] }, rules: [],
    notify: { ntfy: false, about: ['offline', 'restart', 'urgent', 'mains', 'plan'] } };
  assert.deepEqual(hub.saved, { file: plain, secrets: { calendars: { home: '' }, proxmox: '', homeAssistant: '', values: '', alertsInUa: '' }, revision: 'r1' });

  await page.click('#setupPanels .filters button:first-child');
  await panels.nth(4).waitFor();
  assert.equal(await panels.nth(3).locator('input').first().inputValue(), '192.168.1.60', 'the name is taken already');
  await panels.nth(4).locator('input').first().fill('Hall');
  await panels.nth(4).locator('input').first().press('Tab');
  assert.ok(await panels.nth(4).locator('input').nth(1).evaluate((input) => input === document.activeElement), 'Tab goes to the next field');
  await panels.nth(1).locator('button').click(); // removes the panel with the odd name
  await page.locator('#setupChoices .item').first().getByRole('checkbox', { name: 'Hall' }).check();
  await panels.nth(2).locator('input').nth(1).fill('http://wrong');
  await save();
  assert.equal(hub.saved, null, 'a wrong address stays on the page');
  await panels.nth(2).locator('input').nth(1).fill('192.168.1.60');
  hub.refusal = 'two panels have the name "a"';
  await save();
  await page.locator('#setupNote', { hasText: hub.refusal }).waitFor();
  hub.refusal = '';
  assert.deepEqual(hub.saved.file.groups, [{ main: 'Kitchen', others: ['New', 'Hall'], screens: true }]);
  assert.deepEqual(hub.saved.file.panels.map((panel) => panel.name), ['Kitchen', 'New', '192.168.1.60', 'Hall']);

  await page.getByRole('button', { name: 'Add a source' }).click();
  const source = page.locator('#setupChoices .item').last();
  await source.getByLabel('What it is').selectOption('Proxmox server');
  await source.getByLabel('Short name').fill('pve');
  await source.getByLabel('Address').fill('https://192.168.1.5:8006');
  await source.getByLabel('Token').fill('a@pve!b=c');
  await source.getByRole('checkbox', { name: 'New' }).check();
  await save();
  await page.clock.runFor(1500);
  await page.locator('#setupNote', { hasText: 'Saved' }).waitFor();
  assert.deepEqual(hub.saved.file.sources.pve, { type: 'proxmox', url: 'https://192.168.1.5:8006' });
  assert.deepEqual([hub.saved.file.show.New, hub.saved.secrets.proxmox], [['pve'], 'a@pve!b=c']);
  assert.equal(await panels.count(), 3, 'the form shows what the Hub has now');
  await checkRules(page, hub, save);
  await checkPhone(page, hub, save);
  await checkService(page, hub, save);
  await page.click('nav a[href="#state"]');
}

/** Home Assistant as a source, and a rule about one of its values and one about a value that is there. */
async function checkRules(page, hub, save) {
  const items = page.locator('#setupChoices .item');
  await page.getByRole('button', { name: 'Add a source' }).click();
  const source = page.locator('#setupChoices section').nth(2).locator('.item').last();
  await source.getByLabel('What it is').selectOption('Home Assistant');
  await source.getByLabel('Short name').fill('ha');
  await source.getByLabel('Address').fill('http://192.168.1.5:8123');
  await source.getByLabel('Long-lived access token').fill('a-token');
  await source.getByLabel('Entity').fill('sensor.room');
  await source.getByRole('button', { name: 'Add an entity' }).click();
  await source.getByLabel('Entity').nth(1).fill('switch.boiler');
  for (const index of [0, 1]) await source.getByLabel('Caption').nth(index).fill('Boiler'); // the same twice

  await page.getByRole('button', { name: 'Add a rule' }).click();
  const names = items.last().getByRole('combobox', { name: 'Value' }).locator('option');
  assert.ok(!(await names.allTextContents()).includes('Twice'), 'a name that is there twice says nothing');
  await items.last().getByRole('combobox', { name: 'Value' }).selectOption('Claude');
  await items.last().getByRole('spinbutton', { name: 'Limit' }).fill('12.5');
  await page.getByRole('button', { name: 'Add a rule' }).click();
  await items.last().getByRole('combobox', { name: 'Source' }).selectOption('ha');
  const value = items.last().getByRole('combobox', { name: 'Value' });
  assert.deepEqual(await value.locator('option').allTextContents(), ['Boiler (sensor.room)', 'Boiler (switch.boiler)']);
  await value.selectOption('Boiler (switch.boiler)');
  await items.last().getByLabel('Condition').selectOption('is (a word)');
  await items.last().getByRole('textbox', { name: 'Limit' }).fill('on');
  await items.last().getByLabel('Text of the message').fill('The boiler runs');
  await items.last().getByRole('checkbox', { name: 'Kitchen' }).uncheck();
  await items.last().getByRole('checkbox', { name: 'Send it to the phone' }).check();
  await save();
  await page.clock.runFor(1500);
  await page.locator('#setupNote', { hasText: 'Saved' }).waitFor();
  assert.deepEqual(hub.saved.file.sources.ha, { type: 'homeassistant', url: 'http://192.168.1.5:8123', entities: [{ id: 'sensor.room', name: 'Boiler' }, { id: 'switch.boiler', name: 'Boiler' }] });
  assert.equal(hub.saved.secrets.homeAssistant, 'a-token');
  const everywhere = setup.file.panels.map((panel) => panel.name);
  assert.deepEqual(hub.saved.file.rules, [
    { source: 'limits', item: 'Claude', below: 12.5, text: '', panels: everywhere, phone: false },
    { source: 'ha', item: 'switch.boiler', is: 'on', text: 'The boiler runs', panels: everywhere.slice(1), phone: true },
  ]);
}

/** Messages to the phone: the bot, the chat that is found and what to write about. */
async function checkPhone(page, hub, save) {
  const part = page.locator('#setupOther section').first();
  const note = (text) => page.locator('#setupNote', { hasText: text }).waitFor();
  assert.ok(await part.getByRole('button', { name: 'Send a test' }).isDisabled(), 'nothing to test yet');
  await part.getByRole('button', { name: 'Add Telegram' }).click();
  await part.getByLabel('Token of the bot').fill('123456:ABC-DEF_1234');
  await part.getByRole('button', { name: 'Find my chat' }).click();
  await note('Several chats have written');
  const chat = part.getByLabel('Number of the chat');
  assert.equal(await chat.inputValue(), '', 'the page does not choose by itself');
  assert.deepEqual(await part.getByRole('button', { name: /\([0-9]+\)$/ }).allTextContents(), [`${EVIL} (77)`, 'Other (5)'], 'who wrote last comes first');
  await part.getByRole('button', { name: 'Other (5)' }).click();
  await note('Chat found: Other');
  assert.equal(await chat.inputValue(), '5');
  assert.equal(await part.getByRole('button', { name: /\([0-9]+\)$/ }).count(), 0);
  hub.chats = hub.chats.slice(1);
  await part.getByRole('button', { name: 'Find my chat' }).click();
  await note(`Chat found: ${EVIL}`);
  await part.getByRole('checkbox', { name: 'started again' }).uncheck();
  setup.known.telegram = true;
  await save();
  await page.clock.runFor(1500);
  await note('Saved');
  assert.deepEqual(hub.saved.file.notify, { telegramChat: '77', ntfy: false, about: ['offline', 'urgent', 'mains', 'plan'] });
  assert.equal(hub.saved.secrets.telegram, '123456:ABC-DEF_1234');
  await part.getByRole('button', { name: 'Send a test' }).click();
  await note('chat not found');
}

/** The alert server: it is turned on, shows its state, and the panels learn the address of the Hub. */
async function checkService(page, hub, save) {
  const part = page.locator('#setupOther section').nth(1);
  assert.ok((await part.innerText()).includes('siren.pp.ua: fresh data, dan.org.ua: old data. Connected panels: Kitchen, 192.168.1.99'), await part.innerText());
  await part.getByRole('checkbox', { name: 'tells the panels' }).check();
  assert.ok((await part.innerText()).includes('api.open-meteo.com: 1 of 2 fresh'), await part.innerText());
  await part.getByRole('checkbox', { name: 'loads weather' }).check();
  await part.getByLabel('Token of alerts.in.ua').fill('my-token');
  await save();
  await page.clock.runFor(1500);
  await page.locator('#setupNote', { hasText: 'Saved' }).waitFor();
  assert.deepEqual([hub.saved.file.alertServer, hub.saved.file.shareData, hub.saved.secrets.alertsInUa], [true, true, 'my-token']);
  await part.getByLabel('IP address of the Hub').fill('192.168.1.10');
  await part.getByRole('button', { name: 'Connect all panels' }).click();
  await page.locator('#setupNote', { hasText: `${EVIL}: the firmware cannot do all of this` }).waitFor();
  assert.ok((await page.innerText('#setupNote')).includes('New: The panel does not answer'));
  assert.deepEqual(hub.connected, { host: '192.168.1.10', port: 80 });
}

/** The chosen language stays, a phone has no sideways scroll, names never run as code. */
async function checkRest(page) {
  await page.selectOption('#language', 'ru');
  await page.reload();
  await page.waitForSelector('.card');
  assert.equal(await page.innerText('#summary'), 'На связи 2 из 4');
  await page.setViewportSize({ width: 320, height: 700 });
  for (const part of ['screen', 'values', 'calendars', 'history', 'statistics', 'network', 'copies', 'events', 'setup', 'state']) {
    await page.evaluate((name) => { location.hash = name; }, part); // the screen hides the menu
    await page.locator(`#${part}`).waitFor({ state: 'visible' });
    assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), `sideways scroll: ${part}`);
  }
  const back = () => page.evaluate(() => getComputedStyle(document.body).backgroundColor);
  await page.selectOption('#theme', 'dark');
  assert.equal(await back(), 'rgb(14, 17, 22)');
  await page.selectOption('#theme', 'light');
  await page.reload();
  await page.waitForSelector('.card');
  assert.equal(await back(), 'rgb(244, 246, 248)', 'the chosen theme stays');
  assert.equal(await page.evaluate(() => window.hacked), undefined, 'a panel name ran as code');
}

/** The alert of all panels: "no alert" needs a fresh answer of every one. */
async function checkAlertTile(page, hub) {
  const usual = hub.panels;
  const panel = (name, miniAlert, changes) => ({ ...usual[0], name, status: { ...status, miniAlert }, ...changes });
  const silent = {
    offline: panel('Silent', 'unknown', { state: 'offline', reason: 'no-answer' }),
    waiting: panel('Silent', '', { state: 'waiting', status: null }),
    missed: panel('Silent', 'unknown', { reason: 'no-answer' }),
  };
  const cases = [['all clear', panel('B', 'clear'), 'clear', 'No alert', ''], ['active and unknown', silent.offline, 'active', 'ALERT', 'active and unknown'],
    ['stale and unknown', silent.missed, 'stale-active', 'Was on, no data now', 'stale and unknown'],
    ...Object.entries(silent).map(([name, other]) => [`clear and ${name}`, other, 'clear', 'Alert not known', 'Silent'])];
  for (const [name, other, first, big, small] of cases) {
    hub.panels = [panel(name, first), other];
    await page.clock.runFor(11000);
    await page.locator('#panels h3', { hasText: name }).waitFor();
    const texts = await page.locator('.tile').nth(1).locator('span').allInnerTexts();
    assert.deepEqual(texts.slice(1), [big, small], name);
  }
  hub.panels = [];
  await page.clock.runFor(11000);
  await page.locator('#panels .card').first().waitFor({ state: 'detached' });
  assert.equal(await page.locator('.tile .big').nth(1).innerText(), 'Alert not known', 'no panels');
  hub.panels = usual;
}

/** The schedule cannot be read again while the status stays good: an old one is not shown. */
async function checkOldPlan(shown, next, power, view) {
  const [panel] = shown({});
  const at = (read, changes = {}) => ({ ...panel, view: { ...view, read, ...changes } });
  const late = { minute: 1430, today: [[0, 60, 2]], tomorrow: [[1200, 1260, 2]] };
  const none = 'Power The power is on';
  for (const [name, panels, want] of [
    ['too old', [at('2026-12-31T10:50:00Z')], none],
    ['after a second midnight', [at('2026-12-29T11:58:00Z')], none],
    ['after midnight', [at('2026-12-31T11:40:00Z', late)], `${none} Outages today: 20:00–21:00`],
    ['midnight, no next day', [at('2026-12-31T11:40:00Z', { ...late, tomorrow: undefined })], none],
    ['the next panel', [at('2026-12-31T10:50:00Z'), at('2026-12-31T11:58:00Z', late)], `${none} Outages today: 00:00–01:00 Tomorrow: 20:00–21:00`],
    ['read again', [at('2026-12-31T11:59:00Z', { today: [[1140, 1200, 2]] })], `${none} Outages today: 19:00–20:00 Tomorrow: none planned`],
  ]) {
    await next(panels);
    assert.equal(await power(), want, name);
  }
}

/** The screen for a tablet: alert, power, weather and values; nothing old looks like now. */
async function checkScreen(page, hub) {
  const usual = hub.panels;
  const view = { read: '2026-12-31T11:58:00Z', minute: 838, group: '3.1', today: [[0, 1080, 1], [1080, 1110, 2], [1110, 1260, 2], [1260, 1440, 3]], tomorrow: [[0, 1440, 1]],
    weather: { place: EVIL, fresh: true, temp: -3, feels: -7, humidity: 80, wind: 4, code: 71, days: [['2027-01-01', 1, -4]] } };
  const shown = (changes, miniAlert = 'clear') => [{ ...usual[0], view, status: { ...status, miniAlert, miniSvitlobot: 'power on', miniPowerState: 1, ...changes } }];
  const cards = page.locator('#wallCards > *');
  const textOf = async (index) => (await cards.nth(index).innerText()).replace(/\s+/g, ' ');
  const next = async (panels) => {
    hub.panels = panels;
    await page.clock.runFor(11000);
    await page.waitForLoadState('networkidle');
  };
  await page.click('nav a[href="#screen"]');
  await next(shown({}));
  assert.ok(await page.locator('header').isHidden(), 'only the screen');
  assert.ok((await textOf(0)).includes('No alert'), await textOf(0));
  assert.equal(await textOf(1), 'Power The power is on Outages today: 18:00–21:00; maybe: 21:00–24:00 Tomorrow: none planned'.replace('24:00', '00:00'));
  assert.equal(await cards.nth(1).locator('.now').count(), 1);
  assert.ok((await textOf(2)).includes('-3° snow · feels like -7° · humidity 80 % · wind 4 m/s'), await textOf(2));
  await next(shown({ miniSvitlobot: 'power off', miniPowerEmergency: true }, 'active'));
  assert.ok((await cards.first().getAttribute('class')).includes('on') && (await textOf(0)).includes('ALERT'));
  assert.equal(await textOf(1), 'Power The power is off Emergency outages, the schedule does not apply');
  await checkOldPlan(shown, next, () => textOf(1), view);
  hub.alive = false;
  await page.clock.runFor(20000);
  await page.locator('#wallLost').waitFor();
  assert.ok((await textOf(0)).includes('Alert not known') && !(await page.innerText('#wallCards')).includes('The power'));
  hub.alive = true;
  await next(usual);
  await page.click('.wallTop a');
  await page.locator('header').waitFor();
}

/** A silent Hub: no old "no alert" or "online" may look like the state of now. */
async function checkLostHub(page, hub) {
  await page.selectOption('#language', 'en');
  hub.panels[0].status.miniAlert = 'clear';
  await page.clock.runFor(11000);
  const first = page.locator('.card').first();
  await first.locator('.big', { hasText: 'No alert' }).waitFor();
  await page.locator('.tile .big', { hasText: 'Alert not known' }).waitFor(); // the others are silent
  hub.alive = false;
  await page.clock.runFor(11000);
  await page.locator('#problem').waitFor({ state: 'visible' });
  for (const [language, unknown, noAlert] of [['en', 'not known', 'Alert not known'], ['ru', 'неизвестно', 'О тревоге неизвестно'], ['uk', 'невідомо', 'Про тривогу невідомо']]) {
    await page.selectOption('#language', language);
    assert.equal(await page.innerText('#summary'), '');
    assert.equal(await page.locator('.card .good, .card .state.bad').count(), 0, `${language}: an old state looks new`);
    assert.equal(await page.locator('.card.old').count(), 8);
    await page.click('nav a[href="#values"]');
    await page.locator('#sources').waitFor({ state: 'visible' });
    assert.equal(await page.locator('#sources .good, #sources dd.warn').count(), 0, 'the values are not fresh either');
    await page.click('nav a[href="#state"]');
    await first.waitFor({ state: 'visible' });
    assert.equal(await first.locator('.state').innerText(), unknown);
    assert.equal(await first.locator('.big').innerText(), noAlert);
    assert.equal(await page.locator('.tile .big').nth(1).innerText(), noAlert);
    assert.ok((await first.innerText()).includes('0.6.2'), 'the other values stay');
    assert.ok((await first.innerText()).includes(`limits: ${unknown}`), 'what it shows is not known either');
  }
  hub.alive = true;
  await page.clock.runFor(11000);
  await page.locator('#problem').waitFor({ state: 'hidden' });
  assert.equal(await page.innerText('#summary'), "На зв'язку 2 з 4");
  assert.equal(await first.locator('.big').innerText(), 'Тривоги немає');
  assert.equal(await first.getAttribute('class'), 'card');
  assert.equal(await page.locator('#sources .good').count(), 2, 'fresh again, with the colour of the value');
}

async function main() {
  checkTexts();
  const browser = await chromium.launch();
  try {
    const page = await browser.newPage();
    const hub = { alive: true, panels: reply.panels, chats: [{ id: '5', name: 'Other' }, { id: '77', name: EVIL }] };
    page.on('pageerror', (error) => { throw error; });
    await page.clock.install({ time: new Date(now) });
    await page.route('**/*', (route) => serve(route, hub));
    await page.goto('http://hub.local/');
    await page.waitForSelector('.card');
    await checkEnglish(page);
    await checkHistory(page);
    await checkStatistics(page);
    await checkNetwork(page, hub);
    await checkCopies(page);
    await checkRestore(page, hub);
    await checkSetup(page, hub);
    await checkRest(page);
    await checkLostHub(page, hub);
    await page.selectOption('#language', 'en');
    await checkAlertTile(page, hub);
    await checkScreen(page, hub);
  } finally {
    await browser.close();
  }
  console.log('The page: all checks passed');
}

main().catch((error) => { console.error(error); process.exit(1); });
