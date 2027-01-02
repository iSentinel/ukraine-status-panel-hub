# Shared downloads

Every panel loads weather, exchange rates and the outage schedule by itself. With
several panels at home the same answers come several times. The Hub can load them
once and give them to all panels.

**Without the Hub a panel works as before.** When the Hub does not answer, or has
no fresh answer, the panel asks the source itself. Alerts never go this way: a
panel always asks for them itself ([ALERT_SERVER.md](ALERT_SERVER.md) is an
addition).

A panel also needs less memory and time for this: at home it asks without the
encryption that the public sources need.

## How to turn it on

The panels need a firmware with the setting "Hub", which is **newer than 0.7.0**.
An older one goes on loading everything itself.

1. **Setup**, **The Hub for the panels**: tick **The Hub loads weather, rates and
   the outage schedule for all panels** and press **Save**.
2. Check the IP address of the Hub at home and press **Connect all panels**.
3. When the panels have asked for something, the card shows the sources and how
   many of their answers are fresh.

Without the page: `"shareData": true` in `panels.json`, and the address of the
Hub, such as `192.168.1.10:8080`, in the setting of each panel.

## What the Hub loads

| Data | Source | At most this old |
|---|---|---|
| Weather | api.open-meteo.com | 10 min |
| Air quality | air-quality-api.open-meteo.com | 30 min |
| Rates | api.privatbank.ua, api.monobank.ua, the file with the monobank rates of USP Mini | 10 min |
| Rates of the National Bank | bank.gov.ua | 30 min |
| Outage schedule | svitlopulse.andrewboyko.name | 30 s |
| Backup of the schedule | outage-data-ua on GitHub | 10 min |

It loads only what a panel has asked for in the last two hours, and renews it in time,
so that no panel has to wait. The outage schedule is different: its source makes a
new one every 30 seconds, and a panel reads two answers that have to belong
together, the summary and then its group. The Hub loads them when a panel asks and
never gives a group that is older than the summary. An answer that is too old is never given away.
The age counts from the source, also when a server on the way had kept the answer,
and every answer says it (`Age`, in seconds).

## For developers

`GET http://HUB:8080/load/ADDRESS`, where ADDRESS is the public one without
`https://`. The answer is the same as from the source, also in parts (`Range`).
The list of allowed addresses is in `internal/share/allowed.go`; everything else
gets HTTP 403. HTTP 503 means: no fresh answer now, ask the source. The Hub
answers within a second.

- The address needs no password, because the data is public and a panel does not
  know the password of the Hub. The Hub remembers the addresses in memory only;
  that of the weather holds the place of your home, as it does at Open-Meteo.
- There is no encryption at home: a device in your network could change the
  weather or the schedule on the way. Alerts and new firmware never go this way.
- Limits: 64 different answers, 256 KB each, 10 s for a source.
