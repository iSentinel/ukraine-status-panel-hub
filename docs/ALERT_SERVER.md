# The alert server of the Hub

The Hub can ask several alert services every few seconds and tell your panels
about an alert at once, over a connection that stays open. It is the "Own alert
server" of USP Mini, built into the Hub: one installation, no Python.

**The panels go on checking alerts themselves.** They use the Hub as one more
source. When the Hub is off or wrong, they work as before. What a panel does
with the two answers:
[ALERT_RELAY.md of USP Mini](https://github.com/iSentinel/ukraine-status-panel-mini/blob/main/docs/ALERT_RELAY.md).

The panel is a reminder. Always follow the official alert signals.

## How to turn it on

The panels need the firmware 0.7.0 or newer.

1. **Setup**, **The Hub for the panels**: tick **The Hub tells the panels about
   an alert** and press **Save**. The Hub makes a key by itself.
2. Check the IP address of the Hub at home and press **Connect all panels**. The
   Hub writes its address and the key to every panel. Nothing else changes there.
3. The card shows the services and the connected panels after a few seconds.

Fix the address of the Hub in the router, otherwise the panels lose it one day.
A firewall must let TCP port 8642 in from the home network. Do not open the port
to the internet.

When you turn the server off in the Hub, turn it off on the panels too: tab
"Alerts", card "Own alert server". Otherwise they go on looking for it.

## Without the page

`"alertServer": true` in `panels.json`, the option `-data` with a folder, and a
key of 32 letters and digits in the environment, for example from
`openssl rand -hex 16`:

```
USP_HUB_ALERT_KEY=0123456789abcdef0123456789abcdef
```

Enter the same key, the address of the Hub and the port 8642 on every panel. The
option `-alerts :8643` chooses another port.

## Services it asks

| Service | How often | Token |
|---|---|---|
| siren.pp.ua, a copy of the official list | every 5 s | none |
| alerts-api.dan.org.ua, a copy of the official list | every 10 s | none |
| alerts.in.ua | every 12 s | your own, not needed |

An alert of any service counts. "No alert" needs a fresh answer of every
service. While one is silent, the Hub passes on alerts of the others but says
"not known" instead of "no alert". A service that refuses a request is left
alone for 5 minutes.

The token of alerts.in.ua is personal
([request one](https://alerts.in.ua/api-request)). It stays in the Hub. Without
the page: `USP_HUB_ALERTS_IN_UA_TOKEN`. Reading alerts.in.ua is checked with
made-up answers only, not with a real token yet.

## Good to know

- The messages are signed with the key but not encrypted: a device at home can
  see which region is watched, but cannot make a false alert.
- The key goes to the panels over the home network without encryption, like
  everything on their pages.
- The Hub asks the services all the time while this is on. Do not run the Python
  server `tools/alert_relay` next to it: both use the port 8642.
- After a change of the setup the Hub starts again and the panels connect again
  after 5 to 60 seconds.
