# Your own values on the panels

USP Hub can show values on the "Home server" screen of the panels: the charge
of a UPS, the load of a Proxmox server, sensors of Home Assistant, or anything your own programs know,
for example [the limits of Claude and ChatGPT](AI_LIMITS.md). The Hub reads
its sources once a minute, and when a panel has several, it shows them in
turn, a new one every minute.

The panel needs its "Home server" screen: on its page, Screens, Screen
rotation, Home server. The Hub does not switch this screen on
itself.

## What to write into panels.json

The same can be set in the browser: [SETUP.md](SETUP.md).

```json
{
  "language": "en",
  "panels": [
    {"name": "Kitchen", "host": "192.168.1.50"}
  ],
  "sources": {
    "ups": {"type": "nut", "title": "UPS", "address": "192.168.1.5:3493", "ups": "ups"},
    "server": {"type": "proxmox", "url": "https://192.168.1.4:8006", "ca": "/etc/usp-hub/pve-root-ca.pem"},
    "ai": {"type": "values"}
  },
  "show": {
    "Kitchen": ["ups", "server", "ai"]
  }
}
```

- `language`: the words on the screen: `uk` (used when nothing is written),
  `ru` or `en`.
- `sources`: at most 8. You choose the name: small letters, digits and `-`.
- `show`: which panel shows which sources. A panel that is not named here gets
  nothing from the Hub.

A value can also send a message, such as "the UPS is below 30 %": [RULES.md](RULES.md).

The page of the Hub shows the last values of every source, or why they are
missing.

### `nut`: a UPS

The Hub asks the program `upsd` of [Network UPS Tools](https://networkupstools.org/)
for the charge, the load, the time left and whether the power is on. `address`
is where `upsd` runs, `ups` is the name of the UPS there. The Hub only reads and
does not sign in.

While the UPS runs on battery, the panel shows only this screen, without
taking turns, until the power is back.

### `proxmox`: a Proxmox VE server

Processor, memory, the fullest storage and how many virtual machines and
containers run. Several servers of one cluster are counted together.

1. Create a token that may only look, on the Proxmox server:

   ```sh
   pveum user add usp-hub@pve
   pveum acl modify / --users usp-hub@pve --roles PVEAuditor
   pveum user token add usp-hub@pve hub --privsep 0
   ```

2. Write it into the environment of the Hub, never into `panels.json`:
   `PROXMOX_TOKEN=usp-hub@pve!hub=THE-SECRET`.
3. Copy `/etc/pve/pve-root-ca.pem` from the server and name the file in `ca`.
   With it the Hub knows that it talks to your server. Leave `ca` out only when
   the server has a certificate that browsers accept.

### `homeassistant`: sensors of Home Assistant

Up to four entities: temperatures, a meter, a switch.

1. In Home Assistant open your profile, **Security**, **Long-lived access
   tokens**, and create a token.
2. Write it into the environment of the Hub, never into `panels.json`:
   `USP_HUB_HA_TOKEN=THE-TOKEN`. Or enter it on the page: [SETUP.md](SETUP.md).
3. Name the entities, as they stand in Home Assistant under **Settings**,
   **Devices & services**, **Entities**:

   ```json
   "home": {
     "type": "homeassistant",
     "title": "Home",
     "url": "http://192.168.1.5:8123",
     "entities": [
       {"id": "sensor.living_room_temperature", "name": "Living room"},
       {"id": "switch.boiler"}
     ]
   }
   ```

Without `name` the Hub takes the name from Home Assistant. The unit comes from
there too. An entity that is missing or not available is shown as a dash.

The Hub only reads states. **The token of Home Assistant can do all that its
user can**, so create a user without administrator rights for the Hub. Without
encryption (`http://`) the Hub talks only to an address at home.

### `values`: your own programs

A program sends its values to the Hub:

```sh
curl http://ADDRESS-OF-THE-HUB:8080/api/values/ai \
  -H "Authorization: Bearer $USP_HUB_VALUES_KEY" \
  -d '{"title":"Heating","ttl":300,"items":[{"name":"Water","v":54.5,"u":"°C","d":1}]}'
```

The key is any text of at least 16 characters, in the variable
`USP_HUB_VALUES_KEY` of the Hub: `openssl rand -hex 24` makes a good one. The
text has the same form as `/api/widgets` of the panel, see
[LOCAL_API.md](https://github.com/iSentinel/ukraine-status-panel-mini/blob/main/docs/LOCAL_API.md)
of USP Mini: at most 512 bytes and 4 values. `v` is a number, a text, or `null`
for "not known". `ttl` says for how many seconds the values are fresh, 10 to 3600.

| Answer | Meaning |
|---|---|
| 204 | taken |
| 400 | the text is wrong, the answer says where; the last good values stay |
| 401 | the key is wrong or missing |
| 404 | `panels.json` has no source of the type `values` with this name |
| 413 | the text is too long |

## Where the variables go

Docker: into `.env` next to `compose.yaml`, then `docker compose up -d`. Files
such as the certificate must also be named under `volumes`. Debian: into
`/etc/usp-hub/usp-hub.env`, then `sudo systemctl restart usp-hub`.

## Good to know

- **Alerts come first.** The panel checks for alerts itself, with or without
  the Hub. When it needs its memory for that, it refuses the values, and the
  Hub tries again a minute later.
- **The screen keeps one text.** If another program sends to `/api/widgets` of
  the same panel, the two replace each other. Send to the Hub instead.
- **Energy saving by the UPS charge.** A panel that dims itself by the UPS
  charge takes it from this screen. While other values are on the screen, it
  does not know the charge. On such a panel show only the UPS.
- **Old values** are never shown as new ones: the panel gets only the time
  that is left. Values that are too old are not sent at all.
- **The network at home is not encrypted.** The key for `values` can be read
  by someone who watches your network. With it one can only send values for
  the screens.
