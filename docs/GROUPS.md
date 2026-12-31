# Panels that work together

By default every panel is set up and works on its own, also with USP Hub. If you
wish, several panels can share their settings and show the same screens at the
same time. The models may be different.

## Setup

In the browser: [SETUP.md](SETUP.md). Or in the file:

1. Choose the main panel. The others take its settings and lose their own, so
   save them first: [SETTINGS_COPIES.md](SETTINGS_COPIES.md).
2. Write the group into `panels.json`:

   ```json
   {
     "panels": [
       {"name": "Kitchen", "host": "192.168.1.50"},
       {"name": "Office", "host": "192.168.1.51"},
       {"name": "Hall", "host": "192.168.1.52"}
     ],
     "groups": [
       {"main": "Kitchen", "others": ["Office", "Hall"], "screens": true}
     ]
   }
   ```

3. Start the Hub again. Two or three minutes later the panels are the same.

| Field | Meaning |
|---|---|
| `main` | the panel that you set up from now on |
| `others` | the panels that take its settings |
| `screens` | `true`: all show the same screen at the same time; without it they share only the settings |

There can be several groups. A panel can be in one of them only.

## What is shared

| Shared | Stays with each panel |
|---|---|
| screens, their order and times, own screens | network, name, passwords and keys |
| region and look of the alerts | brightness, colours and turn of the picture |
| weather places, currencies, fuel, sports | MQTT and PC sensors (AIDA64) |
| language, time zone, theme, night mode | SvitloBot, history on the panel, beta versions |

## Good to know

- **Alerts come first.** Every panel finds alerts by itself, as before. During
  an alert, or while a panel does not know whether there is one, the Hub changes
  neither its settings nor its screen.
- When the main panel has an alert, does not answer or gives no good settings,
  the others get no shared settings until it is well again. Values and calendar
  events of the Hub go on.
- Change settings on the main panel. The others get them within about six
  minutes. A change on another panel is replaced within about an hour.
- The Hub writes only what differs, because the memory of a panel wears out.
- Once a minute the Hub compares the screens and, when they differ, starts the
  same one on all panels. In between the panels count the time themselves, so
  they may change screens a few seconds apart. A touch on one panel changes only
  that panel, until the next minute.
- **Different models.** Some firmware has no screen for the mains voltage, power
  cuts or another function. Then the page of the Hub names the screen. Turn it
  off on the main panel, and all go together. The page also names settings that
  a firmware does not take.
- The same settings do not mean the same data: every panel asks the weather and
  the rates itself. Values and calendars of the Hub are set for each panel in
  `sources` and `calendars`.
- Without the Hub, or when you remove the group, all panels go on with the
  settings that they have.

## Test with real panels

Automatic tests let seven made-up panels of different models work together for a
day (`internal/fleet/group_test.go`). They cannot test memory, Wi-Fi and the
glass. With 5 to 7 real panels:

1. Save the settings of all panels. Let them work for a day without a group and
   note free memory, signal and restarts from the history of the Hub.
2. Make a group of all panels with `"screens": true`. After five minutes compare
   the settings and film all panels for two minutes: the same screens, changed
   at most three seconds apart.
3. Leave them for a day. Free memory, restarts and lost answers must be as before.
4. Start the test alert on one panel: it must show it at once, the others go on.
5. Turn off one panel, then the router. The others go on, and all come back
   together within five minutes.
6. Change the theme on the main panel, then on another one. The first change must
   reach all, the second one must go away within an hour.
7. Update the firmware of one panel. It must join again by itself.
8. Put the saved settings back.
