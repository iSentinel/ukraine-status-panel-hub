# Your calendars on the panels

USP Hub reads calendars and sends their next events to the panels. A panel
shows them on the screen "Sport and events" and reminds of them on the whole
screen, see [EVENTS.md](https://github.com/iSentinel/ukraine-status-panel-mini/blob/main/docs/EVENTS.md)
of USP Mini. With the Hub you do not need the script `calendar_push.py`.

## Setup

In the browser: [SETUP.md](SETUP.md). Or in the file:

1. Find the link of the calendar in the ICS format. In Google Calendar it is
   "Secret address in iCal format" in the settings of the calendar. Outlook,
   iCloud and Nextcloud give such a link too. The Hub takes links that begin
   with `https://` or `webcal://`.
2. Give the calendar a name (small letters, digits and `-`) and write it into
   `panels.json`, at most 8 calendars:

   ```json
   {
     "panels": [
       {"name": "Kitchen", "host": "192.168.1.50"}
     ],
     "timezone": "Europe/Kyiv",
     "calendars": {
       "family": {"panels": ["Kitchen"], "remind": 30}
     }
   }
   ```

3. Put the link into the environment of the Hub, never into `panels.json`. The
   variable is `USP_HUB_CALENDAR_` and the name in capital letters, with `_`
   in place of `-`:

   ```text
   USP_HUB_CALENDAR_FAMILY=https://calendar.google.com/calendar/ical/.../basic.ics
   ```

   Debian: into `/etc/usp-hub/usp-hub.env`, then
   `sudo systemctl restart usp-hub`. Docker: into `.env`, and a line for the
   variable under `environment` in `compose.yaml`, then `docker compose up -d`.
4. On the page of the panel, switch on the screen "Sport and events" and tick
   "My events" in its card. Reminders come without this screen too.

| Field | Meaning |
|---|---|
| `panels` | names of the panels that show this calendar |
| `remind` | minutes before an event when the panel reminds of it, 0 to 10080 (a week); 30 when left out, -1 for no reminder |
| `timezone` | the time zone of the panels; `Europe/Kyiv` when left out |

## Good to know

- The Hub reads a calendar every 15 minutes and looks 30 days ahead. A panel
  gets the nearest 8 events of all its calendars together. It gets a list only
  when something has changed, and once an hour.
- Repeated, moved and cancelled events are worked out by the Hub. Events that
  repeat every hour or more often are shown once.
- **Alerts come first.** A reminder never covers an alert. When the panel needs
  its memory, it refuses the list, and the Hub tries again a minute later.
- When a calendar cannot be read, its last events stay until they are over.
- The Hub replaces the list that `calendar_push.py` or Home Assistant sent to
  the same panel. Events written on the page of the panel stay.
- **The link is a secret:** whoever has it can read the calendar. The Hub does
  not write it into its log. Its page shows only how many events there are,
  not their texts. The texts go to the panels over the home network without
  encryption.
