<h1 align="center">🇺🇦 Ukraine Status Panel Hub</h1>
<p align="center"><strong>Optional self-hosted companion server for Ukraine Status Panel.</strong></p>
<p align="center">LAN data offload · Fleet management · Smart home · Energy monitoring · OTA</p>
<p align="center"><img src="https://img.shields.io/badge/Status-In_development-orange?style=for-the-badge" alt="In development"> <img src="https://img.shields.io/badge/Go-1.26+-00ADD8?style=for-the-badge&logo=go" alt="Go 1.26 or newer"> <img src="https://img.shields.io/badge/Docker-Compose-2496ED?style=for-the-badge&logo=docker" alt="Docker Compose"></p>

[English](#overview) · [Українська](README_UA.md) · [Русский](README_RU.md)

## Overview

USP Hub is designed to offload resource-intensive network requests, parsing, caching and aggregation from embedded panels to a local server. It is optional: existing standalone firmware functionality must remain available without the Hub.

**Status:** first version in development: one page with the state of all panels (online, version, memory, Wi-Fi, restarts), and values of a UPS, a Proxmox server or your own programs on the panels ([docs/VALUES.md](docs/VALUES.md)), and events from your calendars ([docs/CALENDARS.md](docs/CALENDARS.md)), and copies of the settings of the panels ([docs/SETTINGS_COPIES.md](docs/SETTINGS_COPIES.md)), and panels that share settings and screens ([docs/GROUPS.md](docs/GROUPS.md)). It writes to Telegram or ntfy when a panel is lost or the power goes off ([docs/NOTIFICATIONS.md](docs/NOTIFICATIONS.md)). It counts air alerts and power outages by days and months ([docs/STATISTICS.md](docs/STATISTICS.md)). A tablet or a TV can show the state of the home in large letters ([docs/SCREEN.md](docs/SCREEN.md)). It reads sensors of Home Assistant, and rules show a message on the panels, for example when the UPS is below 30 % ([docs/RULES.md](docs/RULES.md)). It can be the alert server of the panels, which go on checking alerts themselves ([docs/ALERT_SERVER.md](docs/ALERT_SERVER.md)). It can load weather, rates and the outage schedule once for all panels, which load them themselves without the Hub ([docs/SHARED_DATA.md](docs/SHARED_DATA.md)). It shows when a panel was without its network and the likely cause ([docs/NETWORK.md](docs/NETWORK.md)). Everything can be set up in the browser ([docs/SETUP.md](docs/SETUP.md)). Only the shared downloads need a new firmware. No release yet, it is built from this repository: [installation](docs/INSTALL_EN.md).

**Usable now without the server:** a script that shows how much of your Claude and ChatGPT (Codex) limits is left on USP Mini ([docs/AI_LIMITS.md](docs/AI_LIMITS.md)).

## Planned features

| Area | Scope |
|---|---|
| Fleet | Discovery, authenticated pairing, inventory, groups, profiles and diagnostics |
| Data | Weather, outages, currencies, crypto, sports, calendars and RSS |
| Smart home | MQTT, Home Assistant, Zigbee2MQTT, ESPHome and Shelly |
| Energy | UPS Manager, NUT, SNMP and validated read-only inverter adapters |
| Widgets | Typed sensor registry, AIDA64 and bounded declarative widgets |
| OTA | Verified artifacts, exact board compatibility, opt-in canaries and health checks |
| Web UI | Responsive light/dark interface in English, Ukrainian and Russian |

## Target deployment

Debian 13 OCI images for amd64 and arm64, native unprivileged Proxmox LXC/VM, and optional router and RPM profiles subject to validation. Proposed stack: Go, embedded web assets, SQLite WAL and Mosquitto or an existing MQTT broker.

## Compatibility and safety

- Initial integration targets USP Mini ESP8266 and ESP32 variants; actual support requires testing.
- Preserve standalone alerts, local fallback, recovery and direct OTA.
- Local-only telemetry by default; authenticated pairing and per-device access controls.
- No automatic firmware variant changes or unattended updates without validated safeguards.
- Panels are supplementary reminders, not official warning systems.

## Development

- [Roadmap](ROADMAP.md)
- [Collector of diagnostic reports](collector/README.md): a separate service for the developer, not a part of the Hub
- Checks: `go test ./...` and `node tests/page.cjs` (needs Playwright)
- [Original architecture RFC](https://github.com/iSentinel/ukraine-status-panel-mini/issues/502)
- [Issues](https://github.com/iSentinel/ukraine-status-panel-hub/issues)
- [Pull requests](https://github.com/iSentinel/ukraine-status-panel-hub/pulls)

## Related projects

- [Ukraine Status Panel Mini](https://github.com/iSentinel/ukraine-status-panel-mini)
- [Ukraine Status Panel](https://github.com/iSentinel/ukraine-status-panel)
- [UPS Manager](https://github.com/iSentinel/powerwatch-telegram)

Server-side development takes place here; firmware-side changes remain in the respective panel repositories.

License: not yet selected.
