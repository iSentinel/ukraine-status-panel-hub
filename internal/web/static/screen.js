// The part "Screen": the state of the home in large letters, for a tablet or a TV.
'use strict';

const DAY_MINUTES = 1440;
const PLAN_OLD_MS = 3600000; // a new schedule may be in force since; view.go has the same limit
const VIEW_OLD_MS = 2 * 3600000; // an alert can hold back the schedule and the weather

const isScreenOpen = () => !byId('screen').hidden;

/** Minutes of the day as a time: 1080 is 18:00. */
const clockText = (minutes) => `${String(Math.floor(minutes / 60) % 24).padStart(2, '0')}:${String(minutes % 60).padStart(2, '0')}`;

/** The first panel that answers and has what is asked for. */
const panelWith = (has) => (lost ? [] : data.panels).find((panel) => panel.state === 'online' && panel.view && has(panel));

/** Slots of one kind; parts that follow each other are joined. */
function joined(slots, kind) {
  const all = [];
  for (const [start, end, its] of slots) {
    if (its !== kind) continue;
    if (all.at(-1)?.[1] === start) all.at(-1)[1] = end;
    else all.push([start, end]);
  }
  return all;
}

/** A day as a bar with its outages, and the same in words. */
function dayLine(name, slots, minute) {
  const made = element('div', 'day');
  const bar = element('div', 'bar');
  bar.ariaHidden = true;
  for (const [start, end, kind] of slots) {
    const part = element('span', `kind${kind}`);
    part.style.left = `${start / DAY_MINUTES * 100}%`;
    part.style.width = `${(end - start) / DAY_MINUTES * 100}%`;
    bar.append(part);
  }
  if (minute !== undefined) {
    const mark = element('span', 'now');
    mark.style.left = `${minute / DAY_MINUTES * 100}%`;
    bar.append(mark);
  }
  const times = (kind) => joined(slots, kind).map(([start, end]) => `${clockText(start)}–${clockText(end)}`).join(', ');
  const words = [times(2) || texts.wall.noOutage, times(3) && `${texts.wall.maybe}: ${times(3)}`].filter(Boolean).join('; ');
  made.append(element('p', '', `${name}: ${words}`), bar);
  return made;
}

/** The schedule of one panel for today and tomorrow, moved on when midnight has passed since; null when it is too old. */
function daysOf(view) {
  const age = Date.parse(data.now) - Date.parse(view.read);
  if (view.minute < 0 || age > PLAN_OLD_MS) return null;
  const minute = view.minute + Math.floor(age / 60000);
  if (minute < DAY_MINUTES) return { minute, today: view.today, tomorrow: view.tomorrow };
  return { minute: minute - DAY_MINUTES, today: view.tomorrow };
}

/** Power: what a panel sees itself, and the schedule. */
function powerCard() {
  const words = texts.wall;
  const mains = (lost ? [] : data.panels).filter((panel) => panel.state === 'online' && !panel.reason).map((panel) => panel.status.miniSvitlobot);
  const isOn = mains.includes('power on');
  const isOff = mains.includes('power off');
  const planned = panelWith(({ status, view }) => status.miniPowerState === 1 && !status.miniPowerEmergency && daysOf(view)?.today);
  const isEmergency = !lost && data.panels.some((panel) => panel.state === 'online' && panel.status.miniPowerEmergency);
  if (!isOn && !isOff && !planned && !isEmergency) return null;
  const made = element('article', `card ${isOff && !isOn ? 'on' : ''}`.trim());
  made.append(element('h3', '', words.power));
  // Panels that do not agree: nothing is said about now.
  if (isOn !== isOff) made.append(element('p', 'big', isOn ? words.mainsOn : words.mainsOff));
  if (isEmergency) made.append(element('p', 'warn', words.emergency));
  const days = planned && daysOf(planned.view);
  if (days) made.append(dayLine(words.today, days.today, days.minute));
  if (days?.tomorrow) made.append(dayLine(words.tomorrow, days.tomorrow));
  return made;
}

/** The words for a WMO number of the weather. */
function weatherText(code) {
  const until = [[0, 'clear'], [2, 'partly'], [3, 'cloudy'], [48, 'fog'], [57, 'drizzle'], [67, 'rain'], [77, 'snow'], [82, 'rain'], [86, 'snow'], [99, 'storm']];
  return texts.wall.sky[until.find(([last]) => code <= last)?.[1]] || '';
}

const degrees = (value) => `${value > 0 ? '+' : ''}${value}°`;

/** The weather of the first panel that knows it. */
function weatherCard() {
  const words = texts.wall;
  const view = panelWith((panel) => panel.view.weather)?.view;
  if (!view) return null;
  const { place, fresh, temp, feels, humidity, wind, code, days } = view.weather;
  const isOld = !fresh || Date.parse(data.now) - Date.parse(view.read) > VIEW_OLD_MS;
  const made = element('article', `card ${isOld ? 'old' : ''}`.trim());
  const now = [weatherText(code), `${words.feels} ${degrees(feels)}`, `${words.humidity} ${humidity} %`, wind !== undefined && `${words.wind} ${wind} ${words.speed}`];
  made.append(element('h3', '', place), element('p', 'big', degrees(temp)), element('p', '', now.filter(Boolean).join(' · ')));
  if (isOld) made.append(element('p', 'warn', `${texts.oldValues}, ${moment(view.read)}`));
  made.append(table((days || []).slice(0, 4).map(([date, high, low]) => [
    new Date(`${date}T12:00:00`).toLocaleDateString(texts.locale, { weekday: 'long', day: 'numeric', month: 'numeric' }), `${degrees(high)} / ${degrees(low)}`,
  ])));
  return made;
}

/** Draws the clock; the browser must not wait for the Hub with it. */
function drawClock() {
  if (!isScreenOpen()) return;
  const now = new Date();
  byId('wallTime').textContent = now.toLocaleTimeString(texts.locale, { hour: '2-digit', minute: '2-digit' });
  byId('wallDate').textContent = now.toLocaleDateString(texts.locale, { weekday: 'long', day: 'numeric', month: 'long' });
}

/** Draws the whole screen from the last answer of the Hub. */
function drawScreen() {
  drawClock();
  if (!isScreenOpen() || !data) return;
  byId('wallLost').hidden = !lost;
  byId('wallLost').textContent = texts.lost;
  const alert = alertTile(lost ? data.panels.map(withoutHub) : data.panels);
  const sources = data.sources.filter((source) => source.screen).map(sourceCard);
  byId('wallCards').replaceChildren(...[alert, powerCard(), weatherCard(), ...sources].filter(Boolean));
  byId('wallFull').hidden = !document.fullscreenEnabled || Boolean(document.fullscreenElement);
}

byId('wallFull').addEventListener('click', () => document.documentElement.requestFullscreen());
document.addEventListener('fullscreenchange', drawScreen);
document.addEventListener('part', drawScreen);
document.addEventListener('data', drawScreen);
document.addEventListener('language', drawScreen);
setInterval(drawClock, 1000);
