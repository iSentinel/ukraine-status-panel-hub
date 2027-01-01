# 🇺🇦 Ukraine Status Panel Hub

[English](README.md) · [Русский](README_RU.md)

Опціональний локальний сервер для Ukraine Status Panel. Не є обов’язковим для автономної роботи панелей.

**Статус:** перша версія в розробці: одна сторінка зі станом усіх кубиків (зв’язок, версія, пам’ять, Wi-Fi, перезапуски) і значення ДБЖ, сервера Proxmox або ваших програм на кубиках ([docs/VALUES.md](docs/VALUES.md), англійською), події з ваших календарів ([docs/CALENDARS.md](docs/CALENDARS.md), англійською), копії налаштувань кубиків ([docs/SETTINGS_COPIES.md](docs/SETTINGS_COPIES.md), англійською), спільні налаштування й екрани для кубиків, які працюють разом ([docs/GROUPS.md](docs/GROUPS.md), англійською), сповіщення в Telegram або ntfy, коли кубик пропав або зникло світло ([docs/NOTIFICATIONS.md](docs/NOTIFICATIONS.md), англійською), статистика тривог і вимкнень світла за днями й місяцями ([docs/STATISTICS.md](docs/STATISTICS.md), англійською), екран із великим станом дому для планшета або телевізора ([docs/SCREEN.md](docs/SCREEN.md), англійською), датчики Home Assistant і правила, наприклад «заряд ДБЖ нижче 30 %: повідомлення на всіх кубиках» ([docs/RULES.md](docs/RULES.md), англійською), сервер тривог для кубиків, які й далі перевіряють тривоги самі ([docs/ALERT_SERVER.md](docs/ALERT_SERVER.md), англійською), спільне завантаження погоди, курсів і графіка світла для всіх кубиків ([docs/SHARED_DATA.md](docs/SHARED_DATA.md), англійською), здоров’я мережі: коли кубик був без зв’язку й імовірна причина ([docs/NETWORK.md](docs/NETWORK.md), англійською), налаштування хаба в браузері ([docs/SETUP.md](docs/SETUP.md), англійською). Нова прошивка потрібна лише для спільного завантаження. Випуску поки немає, програма збирається з цього репозиторію: [встановлення](docs/INSTALL_UA.md).

**Уже працює без сервера:** скрипт, який показує на USP Mini залишок лімітів Claude і ChatGPT (Codex) ([docs/AI_LIMITS.md](docs/AI_LIMITS.md), англійською).

Заплановано: керування пристроями, кешування даних, погода, графіки відключень, валюти, MQTT, Home Assistant, AIDA64, моніторинг енергії та перевірені OTA-оновлення. Цільові платформи: Debian 13, Docker, Proxmox LXC/VM. Локальна телеметрія за замовчуванням, автентифікація пристроїв та збереження автономних функцій.

[Дорожня карта](ROADMAP.md) · [Початковий RFC](https://github.com/iSentinel/ukraine-status-panel-mini/issues/502) · [USP Mini](https://github.com/iSentinel/ukraine-status-panel-mini)
