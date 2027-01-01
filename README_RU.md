# 🇺🇦 Ukraine Status Panel Hub

[English](README.md) · [Українська](README_UA.md)

Опциональный локальный сервер для Ukraine Status Panel. Не требуется для автономной работы панелей.

**Статус:** первая версия в разработке: одна страница с состоянием всех кубиков (связь, версия, память, Wi-Fi, перезапуски) и значения ИБП, сервера Proxmox или ваших программ на кубиках ([docs/VALUES.md](docs/VALUES.md), на английском), события из ваших календарей ([docs/CALENDARS.md](docs/CALENDARS.md), на английском), копии настроек кубиков ([docs/SETTINGS_COPIES.md](docs/SETTINGS_COPIES.md), на английском), общие настройки и экраны для кубиков, которые работают вместе ([docs/GROUPS.md](docs/GROUPS.md), на английском), уведомления в Telegram или ntfy, когда кубик пропал или отключили свет ([docs/NOTIFICATIONS.md](docs/NOTIFICATIONS.md), на английском), статистика тревог и отключений света по дням и месяцам ([docs/STATISTICS.md](docs/STATISTICS.md), на английском), экран с крупным состоянием дома для планшета или телевизора ([docs/SCREEN.md](docs/SCREEN.md), на английском), датчики Home Assistant и правила, например «заряд ИБП ниже 30 %: сообщение на всех кубиках» ([docs/RULES.md](docs/RULES.md), на английском), сервер тревог для кубиков, которые и дальше проверяют тревоги сами ([docs/ALERT_SERVER.md](docs/ALERT_SERVER.md), на английском), общая загрузка погоды, курсов и графика света для всех кубиков ([docs/SHARED_DATA.md](docs/SHARED_DATA.md), на английском), здоровье сети: когда кубик был без связи и вероятная причина ([docs/NETWORK.md](docs/NETWORK.md), на английском), настройка хаба в браузере ([docs/SETUP.md](docs/SETUP.md), на английском). Новая прошивка нужна только для общей загрузки. Выпуска пока нет, программа собирается из этого репозитория: [установка](docs/INSTALL_RU.md).

**Уже работает без сервера:** скрипт, который показывает на USP Mini остаток лимитов Claude и ChatGPT (Codex) ([docs/AI_LIMITS.md](docs/AI_LIMITS.md), на английском).

Запланированы управление устройствами, кеширование данных, погода, графики отключений, валюты, MQTT, Home Assistant, AIDA64, мониторинг энергии и проверенные OTA-обновления. Целевые платформы: Debian 13, Docker, Proxmox LXC/VM. Локальная телеметрия по умолчанию, аутентификация устройств и сохранение автономных функций.

[Дорожная карта](ROADMAP.md) · [Исходный RFC](https://github.com/iSentinel/ukraine-status-panel-mini/issues/502) · [USP Mini](https://github.com/iSentinel/ukraine-status-panel-mini)
