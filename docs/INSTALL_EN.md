# Install USP Hub

[Українська](INSTALL_UA.md) · [Русский](INSTALL_RU.md)

The Hub is one small program for a computer that is always on at home. It asks
every panel for its state once a minute and shows all of them on one page. If
you wish, it also shows values of a UPS, a Proxmox server or your own programs
on the panels: [VALUES.md](VALUES.md), and events of your calendars:
[CALENDARS.md](CALENDARS.md). It changes settings only on
panels that you let work together: [GROUPS.md](GROUPS.md), or when you put a
saved copy back: [SETTINGS_COPIES.md](SETTINGS_COPIES.md). All panels work the
same when it is off.

There are no ready files yet: the commands below build the program from this
repository.

## 1. The list of panels

```
git clone https://github.com/iSentinel/ukraine-status-panel-hub
cd ukraine-status-panel-hub
cp panels.example.json panels.json
```

Write your panels into `panels.json`, at most 32:

| Field | Meaning |
|---|---|
| `name` | any name you like, different for every panel |
| `host` | the IP address of the panel, without `http://`. Names such as `usp-mini.local` often do not work from Docker, so prefer the IP address and reserve it in the router |
| `user` | the login name of the panel's page; leave it out when it is `admin` |

You can also skip this step: with a password of the page the Hub starts with an
empty list, and you add the panels in the browser, see [SETUP.md](SETUP.md).

The file `panels.json` of `tools/panels.py` from USP Mini fits as it is.

## 2. Passwords, only when the panels have one

Passwords never go into `panels.json`. The Hub takes them from two variables:

| Variable | Meaning |
|---|---|
| `USP_PANEL_PASSWORD` | the web password of the panels, the same for all of them |
| `USP_HUB_PASSWORD` | the password of the Hub page; the login name can be anything |

With the first one set, the Hub does not start without the second: otherwise
everyone at home could read panels that you have locked.

## 3a. Start with Docker

When there are passwords, write the two variables into a file `.env` next to
`compose.yaml`, one `NAME=value` in a line. Then:

```
docker compose up -d --build
```

Open `http://ADDRESS-OF-THIS-COMPUTER:8080`. After a change of `panels.json`
run `docker compose restart`, after a change of `.env` run
`docker compose up -d`. The log: `docker compose logs`.

## 3b. Or as a service of Debian 13

This also fits an unprivileged Proxmox container with Debian 13.

```
sudo apt install golang-go
GOTOOLCHAIN=auto CGO_ENABLED=0 go build -o usp-hub ./cmd/usp-hub
sudo install -m 755 usp-hub /usr/local/bin/
sudo install -D -m 644 panels.json /etc/usp-hub/panels.json
sudo install -m 644 packaging/usp-hub.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now usp-hub
```

`GOTOOLCHAIN=auto` lets Go download the newer version that the Hub needs.
When there are passwords, write the two variables into
`/etc/usp-hub/usp-hub.env` and close the file to others:
`sudo chmod 600 /etc/usp-hub/usp-hub.env`. After a change of a file run
`sudo systemctl restart usp-hub`. The log: `journalctl -u usp-hub`.

## What the page shows

- **State.** "No answer" appears after two failed requests in a row, so one
  request lost on Wi-Fi is not reported. The card says what to check.
- **Alert.** As the panel saw it at the last request, up to a minute ago. It
  turns to "not known" as soon as a request fails. The Hub is not an alert
  system: follow the official signals.
- **What happened.** Panels that stopped answering, came back, restarted (with
  the reason) or got new firmware. The last 200 events.
- **History.** Free memory, Wi-Fi signal and lost requests for a day, a week or
  a month. The Hub keeps 30 days: about 0.5 MB for a panel. The service of
  Debian stores them in `/var/lib/usp-hub`, Docker in the volume `history`. A
  Hub started by hand needs `-data FOLDER`, otherwise the history ends with it.

## Safety

- The Hub is for the home network. Do not open its port to the internet: the
  page has no encryption, so a password could be read on the way.
- Without a password the page opens only by an IP address or a home network
  name (`hub`, `hub.local`, `hub.lan`).
- The Hub sends nothing outside the home network, unless you yourself name a
  source of values or a calendar with an address outside it, or turn on the alert server or the shared
  downloads.

## Remove

Docker: `docker compose down -v` (`-v` deletes the history too). Debian: `sudo systemctl disable --now usp-hub`,
then delete `/usr/local/bin/usp-hub`, `/etc/usp-hub`, `/var/lib/usp-hub` and
`/etc/systemd/system/usp-hub.service`.
