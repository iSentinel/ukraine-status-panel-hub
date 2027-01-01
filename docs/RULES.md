# Rules: a message when a value changes

A rule watches one value of a source ([VALUES.md](VALUES.md)) and shows a message
on the panels you choose, or sends it to the phone
([NOTIFICATIONS.md](NOTIFICATIONS.md)). Examples: the UPS is below 30 %, the
boiler is on, the freezer is warmer than -10 °C.

## Set it up

On the page of the Hub open **Setup**, **Rules**, **Add a rule**. Choose the
source, the value and the condition, and where the message goes. Or write it into
`panels.json`:

```json
"rules": [
  {"source": "ups", "item": "Charge", "below": 30, "text": "The UPS is almost empty", "panels": ["Kitchen", "Hall"]},
  {"source": "home", "item": "sensor.freezer", "above": -10, "phone": true},
  {"source": "home", "item": "switch.boiler", "is": "on", "panels": ["Kitchen"]}
]
```

| Field | Meaning |
|---|---|
| `source`, `item` | the source and the name of the value, as it stands on the screen of the panel. For Home Assistant `item` is the entity, such as `sensor.freezer`, because two entities can have the same name |
| `below`, `above`, `is` | one of them: smaller than, larger than, or equal to a word |
| `text` | the message, at most 96 bytes, which is 48 Cyrillic letters. Without it the message has the title, the name and the value |
| `panels` | the names of the panels that show it |
| `phone` | `true`: send it to Telegram or ntfy too |

At most 16 rules.

## How it works

- The message comes once, when the value **begins** to fit. It comes again only
  after the value did not fit in between, and not within ten minutes. When the
  value still fits after these ten minutes, the message comes then.
- The Hub looks at the values every ten seconds, but it reads the sources once a
  minute. A panel gets its message with its next answer, within another minute.
- **Alerts come first.** During an alert a panel gets no message. It waits for
  ten minutes, then the Hub drops it.
- A value that is missing or too old changes nothing. When two values of your own
  program have the same name, a rule about it does nothing and the log says so.
- The Hub begins anew after every change of the setup: a rule that fits then
  tells it once more.
- A message stays on the panel for 20 seconds. Several messages come one a
  minute.
- Rules do not switch anything in the home. Home Assistant is made for that.
