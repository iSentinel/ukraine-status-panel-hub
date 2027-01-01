# USP Hub — development roadmap

Status: the first version is in development; no acceptance gate is completed.

Done so far, a part of HUB-01 and HUB-02: a read-only page with the state of all panels over their HTTP API, an image for Docker, a service for Debian 13 and CI. A part of HUB-04 and HUB-06: the Hub shows values of a UPS (NUT), a Proxmox server and own programs on the panels over their HTTP API ([docs/VALUES.md](docs/VALUES.md)), and the events of calendars with reminders ([docs/CALENDARS.md](docs/CALENDARS.md)). The history of 30 days with graphs, in small text files. Copies of the settings of the panels, which the Hub puts back or gives to a new panel ([docs/SETTINGS_COPIES.md](docs/SETTINGS_COPIES.md)). Groups of panels with the same settings and screens ([docs/GROUPS.md](docs/GROUPS.md)). The setup of the Hub in the browser, with a search for panels ([docs/SETUP.md](docs/SETUP.md)). Messages to the phone through Telegram or ntfy ([docs/NOTIFICATIONS.md](docs/NOTIFICATIONS.md)). Statistics of alerts and power outages for two years ([docs/STATISTICS.md](docs/STATISTICS.md)). A screen for a tablet or a TV ([docs/SCREEN.md](docs/SCREEN.md)). Sensors of Home Assistant, and rules that send a message ([docs/RULES.md](docs/RULES.md)). The alert server of USP Mini inside the Hub ([docs/ALERT_SERVER.md](docs/ALERT_SERVER.md)). Weather, rates and outage schedules loaded once for all panels ([docs/SHARED_DATA.md](docs/SHARED_DATA.md)). Network health: losses of Wi-Fi and unanswered alert checks with their likely causes ([docs/NETWORK.md](docs/NETWORK.md)). Without a database, pairing and MQTT, which the page does not need.

Source: [RFC #502](https://github.com/iSentinel/ukraine-status-panel-mini/issues/502).

## Goal
Optional local companion, never a prerequisite for existing standalone features. Offer installation when a requested feature is unavailable locally. Offload resource-heavy HTTPS, parsing, caching, scheduling and aggregation to improve responsiveness and stability on ESP8266/ESP32-C2. No cloud dependency.

## Architecture
Debian 13 OCI image (amd64/arm64, armv7 subject to testing), native unprivileged Proxmox LXC/VM, optional Fedora/RHEL-compatible RPM packaging. Go single service + embedded web assets + SQLite WAL + Mosquitto (reuse existing broker where possible). Router profile disables history/heavy adapters. One-line signed/versioned installer for Docker/OpenWrt Docker hosts and Proxmox; detect architecture, storage, RAM and Docker support, never assume every router is compatible. GHCR signed digest-pinned releases, GitHub Actions multiarch CI, stable/beta/dev channels, backup/migration/rollback, explicit opt-in auto-update; no privileged container or Docker socket mounted in web service.

## Firmware
Reuse existing cooperative MQTT 3.1.1 transport where feasible; one persistent connection per panel, existing HA topics remain compatible via bridge. Versioned USP Hub topics, capability negotiation (model, board, variant, feature mask, protocol, OTA capacity), bounded messages initially 512 B, sequence/TTL/source timestamp, authenticated pairing, per-device ACL, reconnect jitter, snapshot/delta, priority alert queue. HTTP streaming for OTA/large assets. Measure TLS versus authenticated LAN transport; do not silently downgrade security. No unbounded queues or blocking callbacks. Per-provider Hub Auto / local fallback; local alerts remain independently verified, stale clear never cancels active alert, unknown distinct from clear. No Wi-Fi reset caused solely by Hub failure. Hub-only extras hidden/stale if unavailable. Preserve local UI, clock, recovery and OTA. Optional future slim builds only after parity/size tests.

## Integrations
Weather, outages, currencies (bank/Frankfurter/NBP), crypto, sports, calendars, alert aggregation/map, AIDA64, Shelly, RSS, permitted AI quota APIs, UPS Manager/NUT/SNMP, HA WebSocket state events and REST bootstrap, MQTT/Zigbee2MQTT, ESPHome via HA, direct inverter Modbus TCP/RTU (Deye, Victron, Growatt, Huawei etc subject to model-specific validation). Normalized typed sensor registry with units, freshness, provenance, deduplication and polling limits. Read-only energy adapters initially. Custom bounded declarative widgets, no remote executable code.

## UI
EN/UA/RU, responsive dark/light, fleet inventory, groups, profiles, screen rotation, brightness, notifications, diagnostics, source health, integrations, energy dashboard, history, backup/export, per-device OTA policy. Panel UI offers optional Hub discovery (mDNS/manual IP), pairing, Auto/Standalone and per-feature status. Local-only telemetry default. Existing settings remain authoritative unless explicit profile assignment.

## OTA
Fetch official release manifests and binaries once; verify signed manifest and SHA256, exact board/flash layout/variant/feature mask/channel/protocol and slot reserve, never infer compatibility from filename or version alone. No silent Full/NoShelly/NoPower changes. Unknown mapping blocks update. Per-device opt-in, maintenance window, canary, sequential batches, stop on failure, post-boot version/health verification, retain previous artifact; rollback only where supported, document recovery otherwise. Do not start during active alert or unstable power/network. Stream binary without full RAM buffer; verify on device where supported, otherwise document trust boundary and block unattended OTA until safe. Existing direct OTA remains available.

## Acceptance roadmap
- HUB-00 inventory existing MQTT/HTTP/data providers, memory baseline and threat model.
- HUB-01 Debian13 service, multiarch packaging, installer and CI.
- HUB-02 discovery/pairing, fleet telemetry and existing MQTT interoperability.
- HUB-03 weather/currency offload, per-provider failover and alert priority.
- HUB-04 HA/direct device adapters and energy widgets.
- HUB-05 signed OTA catalog, compatibility tests, canary/rollback.
- HUB-06 remaining providers, profile management, declarative widgets. AI limits: `tools/ai_limits_to_panel.py` works without the server until then ([docs/AI_LIMITS.md](docs/AI_LIMITS.md)).
- HUB-07 24h/72h soak on Ultra/SDC2/other variants, network/power failure injection, router tests.
- HUB-08 after the functions are ready: containers for routers and other small devices. ARM images, little memory and disk space, no additional programs. Until then new functions must keep this possible.
Proposed gates: no regressions in standalone builds or alert timing, preserve existing OTA reserve and Wi-Fi heap guards; measure heap/maxblock/loop latency/reconnects before and after; LAN push p95 <250ms after Hub receives data, 10/50 simulated panels, zero watchdog resets during soak. Resource budgets and deployment commands must be verified before publishing. Concept only, no firmware or deployment changes yet.