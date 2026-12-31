# Limits of Claude and ChatGPT on the panel

The screen shows how many percent of the limits of your own subscription
are left: for Claude the 5 hours and the 7 days, for Codex the limits that
OpenAI reports. OpenAI counts ChatGPT and Codex together on
[many subscriptions](https://help.openai.com/en/articles/20001625-understanding-chatgpt-and-codex-shared-usage-limits);
some have only a limit for the week.

One script does the work: `tools/ai_limits_to_panel.py`. It sends the values
straight to one panel, or to USP Hub. The panel cannot ask for the limits itself,
so the script needs a computer that is always on, for example a container
on a Proxmox server.

The script needs no key. It asks the program `claude` (Claude Code) or
`codex` (Codex CLI) on the same computer, where you are already signed in.
Your sign-in stays with these programs, and the panel gets only names and
percentages. No question goes to a model, so asking uses up nothing. What
you use on the web, on a phone or on another computer counts too, because
the numbers come from the service.

## Setup

You need Ukraine Status Panel Mini with the "Home server" screen, Python 3.8
or newer and `pip install loguru`.

1. Switch the screen on, on the page of the panel: Screens, Screen
   rotation, Home server.
2. Check that the programs are signed in: `claude auth status` and
   `codex login status`. If not: `claude auth login`, `codex login`. The
   sign-in of the Claude desktop app does not count for the program
   `claude`. A key for the API has no such limits.
3. Look at the values without a panel:

   ```sh
   python3 tools/ai_limits_to_panel.py claude codex --show
   ```

   Name only the services you have, for example only `claude`.
4. Run it every 5 minutes (`crontab -e`), as the same user who is signed
   in. Cron does not look for programs in your home folder, so give it the
   folders that `command -v claude codex` names. The ChatGPT app for Linux
   brings its own signed-in `codex` in `/usr/lib/chatgpt/resources`:

   ```text
   PATH=/home/me/.local/bin:/usr/local/bin:/usr/bin:/bin
   */5 * * * * python3 /opt/usp-hub/tools/ai_limits_to_panel.py claude codex --panel http://192.168.1.50
   ```

   With USP Hub, send to the Hub instead. It shows the limits in turn with
   other values and on several panels. Set it up first: [VALUES.md](VALUES.md),
   the type `values`. The line in cron is then:

   ```text
   USP_HUB_VALUES_KEY=the-key-of-the-hub
   */5 * * * * python3 /opt/usp-hub/tools/ai_limits_to_panel.py claude codex --hub http://192.168.1.5:8080/api/values/ai
   ```

`--layout rows` shows a list with the time or the date when each limit
starts again, by the clock of this computer. `--lang` sets the language of
the screen: `uk`, `ru` or `en`. Below 20 % a value is yellow, below 5 % red.
A dash means "not known", never zero.

## Good to know

- **Other values on the Home server screen.** Without the Hub the screen keeps one text: the
  last one sent replaces the one before. Do not send limits to a panel that
  watches the charge of a UPS for its energy saving: while the limits are on
  the screen, the panel does not know the charge.
- **Do not ask more often than every 5 minutes.** After several requests in
  a row Claude gave no limits for about five minutes. The script then says
  "no limits just now", and the screen shows a dash until the next call that
  succeeds.
- **An experimental request.** Claude Code calls the request that the script
  uses (`get_usage`) experimental. If a later version changes it, the script
  says so in its log and the panel shows a dash or takes the screen out of
  the rotation.

## When something is wrong

- `the program "claude" was not found`: cron does not know its folder, see
  the line `PATH` above.
- The panel has a web password: put it into the environment variable
  `PANEL_PASSWORD`.
- `409`: the Home server screen is switched off on the panel.
- `503`: the panel needs its memory for the alert checks just now. The next
  call sends the values again.
- The computer is off: the values turn grey after 15 minutes and leave the
  screen after 45.

## What was checked

- Host tests with made-up programs and a made-up panel:
  `tests/test_ai_limits_to_panel.py`.
- Real limits (31.12.2026): of a ChatGPT subscription from the `codex` of
  the ChatGPT app for Linux (0.180.0-alpha.5.1), and of a Claude
  subscription from Claude Code 2.1.266, both with the few variables that
  cron gives a program.
- The screen was drawn by the screen simulator of USP Mini, with made-up
  limits.
- Not checked yet: a long run, and the values on a real panel.
