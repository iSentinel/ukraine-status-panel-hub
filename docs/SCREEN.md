# A screen for a tablet or a TV

The part **Screen** of the page shows the state of the home in large letters,
without the menu. Open `http://HUB:8080/#screen` on a tablet or a TV and keep
this address as a bookmark.

## What it shows

| Card | Where it comes from |
|---|---|
| Clock and date | the device itself |
| Alert | all panels: an alert of one is enough; "No alert" needs a fresh answer of every panel |
| Power | a panel that watches the mains (SvitloBot), and the outage schedule for today and tomorrow |
| Weather and forecast | the first panel that knows the weather |
| Values of the home | the sources of the Hub, such as a UPS: [VALUES.md](VALUES.md) |

A card without data is not shown. **The schedule and the weather need a firmware
newer than 0.6.2**; until then there are the other cards.

**The screen does not replace an alert siren.** The Hub asks the panels once a
minute, so an alert can come up to a minute late. Follow the official signals.

## Good to know

- Press **Full screen** to hide the browser. Set in the device that its screen
  stays on: a page without encryption may not do that by itself.
- The colours follow the theme that you choose on the page of the Hub in the
  same browser. A dark one is pleasant at night.
- When the Hub is silent the screen says so and shows no old state as the one
  of now.
- The Hub asks each panel for the schedule and the weather every five minutes.
  The panel answers from its memory. During an alert the Hub does not ask.
- A schedule that the Hub could not read again for an hour is no longer shown: a
  new one may be in force. It comes back with the next answer. Weather that is
  older than two hours is marked as old.
