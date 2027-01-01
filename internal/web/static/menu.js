// The menu, the pictures and the theme of the page, in the look of the page of USP Mini.
'use strict';

const THEME_KEY = 'usp-hub-theme';

// Lines in a square of 24 x 24, the same pictures as on the page of USP Mini.
const ICONS = {
  state: 'M3 12h4l3-8 4 16 3-8h4',
  screen: 'M4 5h16v11H4zM12 16v4M8 20h8M8 9h5M8 12h8',
  panels: 'M3 4h18v12H3zM8 20h8',
  alert: 'M12 3l9 17H3zM12 10v4M12 17h0',
  values: 'M4 19V9M10 19V5M16 19v-7M22 19H2',
  calendars: 'M4 6h16v14H4zM4 10h16M8 3v4M16 3v4',
  history: 'M4 4v16h17M7 15l4-5 3 3 6-7',
  statistics: 'M3 20h18M6 20v-6M11 20V9M16 20V5',
  network: 'M3 9a13 13 0 0 1 18 0M6 12.5a8.5 8.5 0 0 1 12 0M9 16a4 4 0 0 1 6 0M12 19.5h0',
  copies: 'M8 8h12v12H8zM4 16V4h12',
  setup: 'M4 7h9M17 7h3M4 17h3M11 17h9M15 4.5v5M9 14.5v5',
  events: 'M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18M12 7v5l3 2',
};

/** Makes the picture with this name. */
function icon(name) {
  const space = 'http://www.w3.org/2000/svg';
  const picture = document.createElementNS(space, 'svg');
  const line = document.createElementNS(space, 'path');
  picture.setAttribute('viewBox', '0 0 24 24');
  picture.setAttribute('aria-hidden', 'true');
  line.setAttribute('d', ICONS[name]);
  picture.append(line);
  return picture;
}

/** Shows the part of the page that the address names, such as #events. */
function openPart() {
  const links = [...document.querySelectorAll('nav a')];
  const chosen = links.find((link) => link.hash === location.hash && !link.hidden) || links[0];
  for (const link of links) {
    document.querySelector(link.hash).hidden = link !== chosen;
    if (link === chosen) link.setAttribute('aria-current', 'page');
    else link.removeAttribute('aria-current');
  }
  // On a phone the menu is one line: keep the chosen part in sight.
  chosen.scrollIntoView({ inline: 'center', block: 'nearest' });
  window.scrollTo(0, 0);
  document.dispatchEvent(new Event('part'));
}

/** Uses the theme and remembers it in this browser; "auto" follows the device. */
function setTheme(theme) {
  document.documentElement.dataset.theme = theme;
  localStorage.setItem(THEME_KEY, theme);
}

for (const link of document.querySelectorAll('nav a')) link.prepend(icon(link.dataset.icon));
window.addEventListener('hashchange', openPart);
openPart();

const themes = document.getElementById('theme');
themes.value = localStorage.getItem(THEME_KEY) || 'auto';
if (!themes.value) themes.value = 'auto'; // an unknown name was kept
setTheme(themes.value);
themes.addEventListener('change', () => setTheme(themes.value));
