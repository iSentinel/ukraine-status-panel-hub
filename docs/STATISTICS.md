# Statistics of alerts and power outages

The part **Statistics** of the page shows for each panel how many air alerts and
power outages there were and how long they were: by days for the last 30 days and
by months for the last 12 months.

## How the Hub counts

- It looks at the answers of the panel once a minute, so a beginning or an end
  may be wrong by about a minute. It asks the panels nothing in addition.
- Alerts are those of the region that is chosen on the panel.
- The power is known only from a panel that watches the mains itself, with
  SvitloBot turned on. The panel and the Hub must go on working without mains,
  for example from a UPS.
- A time when the Hub was off, or the panel was silent for more than three
  minutes, is not counted. "Known for" above each graph says how much time the
  Hub knows about.
- An alert over midnight belongs to the day when it began; its time is shared
  between both days. The days follow the time zone of the setup.
- The Hub starts to count when it is installed: it cannot know older alerts.

## Where it is kept

In the folder `statistics` inside the data folder, the option `-data`: one small
file for every month, for two years. The Hub writes it every ten minutes and when
it stops. Without a data folder the statistics end with the Hub.

A program can read the days of a panel too:

```bash
curl -u me:PASSWORD "http://HUB:8080/api/statistics?panel=Kitchen"
```

Each day `d` has `alert` and `power` with `n` (how many began), `s` (how long
they were, in seconds) and `k` (seconds that the Hub knows about).
