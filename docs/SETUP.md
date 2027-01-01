# Set up the Hub on its page

The part **Setup** of the page changes everything that `panels.json` can hold:
panels, groups, calendars, sources of values, rules, messages to the phone, the alert
server ([ALERT_SERVER.md](ALERT_SERVER.md)), shared downloads
([SHARED_DATA.md](SHARED_DATA.md)),
language and time zone.

## What it needs

- a password of the page, `USP_HUB_PASSWORD`: without it everyone at home could
  change the Hub;
- a folder for the data, the option `-data`. The service for Debian and
  `compose.yaml` have it already.

Then the Hub also starts without `panels.json`, with an empty list.

## How to use it

1. Open **Setup**. **Find in the network** asks every device of the home network
   once and adds the USP Mini panels that answer, or type an address yourself.
   The network is the one of the address that you have opened the Hub with, and
   those of the panels in the list.
2. Give the panels names, add groups ([GROUPS.md](GROUPS.md)), calendars
   ([CALENDARS.md](CALENDARS.md)), sources ([VALUES.md](VALUES.md)), rules
   ([RULES.md](RULES.md)) or messages to the phone ([NOTIFICATIONS.md](NOTIFICATIONS.md)).
3. Press **Save**. The Hub checks everything first. When something is wrong,
   nothing changes and the page says what. Otherwise the Hub starts again with
   the new setup in a second or two. The panels go on working meanwhile.

## Good to know

- The Hub writes to `setup.json` in the data folder and leaves `panels.json` as
  it is. **When `setup.json` is there, the Hub does not read `panels.json`.** To
  go back to `panels.json`, delete `setup.json` and start the Hub again.
- Links of calendars, the Proxmox token, the token of Home Assistant, the key for programs, the token of the
  Telegram bot, the ntfy address, the key of the alert server and the token of
  alerts.in.ua stand in `setup.json` too. Only the user of the Hub can read the file. The page never
  shows them again, it only says that they are saved. What you type on the page
  goes before the variables such as `USP_HUB_CALENDAR_FAMILY`.
- The page of the Hub has no encryption, like the pages of the panels. Use it in
  your home network only.
- The passwords `USP_PANEL_PASSWORD` and `USP_HUB_PASSWORD` stay in the
  environment.
- A panel with a new name begins a new history and new copies of its settings.
- Values that a program has sent are gone after a change of the setup, until the
  program sends them again.
