#!/usr/bin/env python3
"""Show on the panel how much of your Claude and ChatGPT (Codex) limits is left.

The script asks the program "claude" (Claude Code) or "codex" (Codex CLI)
on this computer, where you are already signed in, and sends only names and
percentages to the "Home server" screen of the panel. It never reads,
stores or sends your sign-in, and it uses up nothing: no question goes to
a model.

Each call asks once and sends once, so run the script every 5 minutes, for
example with cron. Setup step by step: docs/AI_LIMITS.md.

The values can go straight to a panel (--panel) or to USP Hub (--hub), which
shows them on several panels in turn with other values. If the panel has a
web password, put it into the environment variable PANEL_PASSWORD (the user
name is "admin"). The Hub needs its key in USP_HUB_VALUES_KEY.

A value that is not known is shown as a dash, never as zero. When no
service answers, nothing is sent: the panel marks the last values as old
and later takes the screen out of the rotation by itself.

Examples:
    python3 tools/ai_limits_to_panel.py claude codex --show --lang en
    python3 tools/ai_limits_to_panel.py claude codex --panel http://192.168.1.50
    python3 tools/ai_limits_to_panel.py claude codex --hub http://192.168.1.5:8080/api/values/ai

Needs: Python 3.8+, loguru (pip install loguru), and the program "claude"
or "codex", signed in with a subscription.
"""

import argparse
import json
import os
import queue
import shutil
import subprocess
import sys
import threading
import time
import urllib.error
import urllib.request
from datetime import datetime

from loguru import logger

WAIT = 40                   # seconds to wait for "claude" or "codex"
MAX_OUTPUT = 1024 * 1024    # characters; more is not read from them
LOW = (20, 5)               # percent left: below them yellow, then red
PANEL_WAIT = 10             # seconds to wait for the panel
TTL = 900                   # seconds the panel takes the values as fresh
KEEP = 1800                 # seconds it then still shows them, marked as old
MAX_BYTES = 512             # the panel refuses a longer text

WORDS = {
    "uk": {"title": "ШІ: залишок", "hours": "год", "days": "дн", "until": "до"},
    "ru": {"title": "ИИ: остаток", "hours": "ч", "days": "дн", "until": "до"},
    "en": {"title": "AI limits left", "hours": "h", "days": "d", "until": "to"},
}


def ask_program(command, requests, answer_of):
    """Start a program, send it lines of JSON and wait for its answer.

    `answer_of` gets every message of the program and returns the answer,
    or None for a message about something else. The program is always
    stopped at the end.
    """
    path = shutil.which(command[0])
    if not path:
        raise ValueError(f'the program "{command[0]}" was not found')
    lines = queue.Queue()

    def read_lines(stream):
        """Pass on at most MAX_OUTPUT characters; None marks the end."""
        left = MAX_OUTPUT
        with stream:
            while left > 0:
                line = stream.readline(left)
                if not line.endswith("\n"):     # the end, or a line cut off
                    break
                lines.put(line)
                left -= len(line)
        lines.put(None)

    program = subprocess.Popen([path, *command[1:]], stdin=subprocess.PIPE, encoding="utf-8",
                               stdout=subprocess.PIPE, stderr=subprocess.DEVNULL)
    # Reading waits in a thread of its own, so that the time limit holds.
    threading.Thread(target=read_lines, args=(program.stdout,), daemon=True).start()
    try:
        program.stdin.write("".join(json.dumps(request) + "\n" for request in requests))
        program.stdin.flush()
        return wait_for_answer(lines, answer_of, command[0])
    finally:
        program.kill()
        program.wait()
        # A program that "claude" or "codex" itself started ends when its
        # input is closed.
        program.stdin.close()


def wait_for_answer(lines, answer_of, name):
    """The first answer among the `lines` of the program `name`."""
    end = time.monotonic() + WAIT
    # The time is checked before every line: other messages may never stop.
    while (left := end - time.monotonic()) > 0:
        try:
            line = lines.get(timeout=left)
        except queue.Empty:
            break
        if line is None:
            raise ValueError(f"{name} ended or wrote too much without an answer")
        answer = answer_of(json.loads(line))
        if answer is not None:
            return answer
    raise ValueError(f"{name} did not answer in {WAIT} seconds")


def limit_item(service, minutes, used, resets, options, words):
    """One limit: how many percent are left.

    `minutes` is the length of the limit's period, `resets` the time when
    it starts again, in seconds since 1970. Each may be None: not known.
    """
    period = ""
    if minutes:
        period = (f" {minutes // 1440}{words['days']}" if minutes >= 1440
                  else f" {minutes // 60}{words['hours']}")
    item = {"name": service + period, "v": None, "u": "%", "d": 0}
    if used is None:
        return item
    left = min(100, max(0, 100 - round(used)))
    item["v"] = left
    if left < LOW[0]:
        item["st"] = "bad" if left < LOW[1] else "warn"
    if options.layout == "rows" and resets:
        # A time within the next 24 hours, otherwise a date.
        form = "%H:%M" if resets - time.time() < 86400 else "%d.%m"
        item["u"] = f"% {words['until']} {datetime.fromtimestamp(resets):{form}}"
    return item


def claude_answer(message):
    """The limits in a message of Claude Code; None for another message."""
    if message.get("type") != "control_response":
        return None
    response = message["response"]
    if response["subtype"] != "success":
        raise ValueError(f"claude: {response.get('error')}")
    usage = response["response"]
    limits = usage.get("rate_limits")
    if not limits and usage.get("rate_limits_available"):
        raise ValueError("claude gives no limits just now: it was asked too often "
                         "or the service does not answer")
    if not limits:
        raise ValueError("claude knows no limits: sign in with \"claude auth login\"")
    return limits


def read_claude(options, words):
    """Ask Claude Code for the limits, as its command /usage shows them.

    No question goes to a model, so asking uses up nothing. In the safe
    mode the user's own hooks and MCP servers are not started.
    """
    limits = ask_program(
        ["claude", "-p", "--safe-mode", "--no-session-persistence", "--verbose",
         "--input-format", "stream-json", "--output-format", "stream-json"],
        [{"type": "control_request", "request_id": "1",
          "request": {"subtype": "get_usage", "skip_behaviors": True}}], claude_answer)
    items = []
    for name, minutes in (("five_hour", 300), ("seven_day", 10080)):
        limit = limits.get(name) or {}
        resets = limit.get("resets_at")
        if resets:
            # Python before 3.11 does not know the "Z" of UTC.
            resets = datetime.fromisoformat(resets.replace("Z", "+00:00")).timestamp()
        items.append(limit_item("Claude", minutes, limit.get("utilization"), resets,
                                options, words))
    return items


def codex_answer(message):
    """The limits in a message of Codex; None for another message."""
    if message.get("id") != 1:
        return None
    if "error" in message:
        raise ValueError("codex: " + message["error"]["message"])
    result = message["result"]
    return (result.get("rateLimitsByLimitId") or {}).get("codex") or result["rateLimits"]


def read_codex(options, words):
    """Ask Codex for the limits that it shares with ChatGPT.

    Some subscriptions have two limits, others only one for the week.
    """
    limits = ask_program(
        ["codex", "app-server"],
        [{"id": 0, "method": "initialize",
          "params": {"clientInfo": {"name": "usp-hub-ai-limits", "version": "1"}}},
         {"method": "initialized"},
         {"id": 1, "method": "account/rateLimits/read"}], codex_answer)
    periods = [limits[name] for name in ("primary", "secondary") if limits.get(name)]
    if not periods:
        raise ValueError("codex reports no limits for this account")
    return [limit_item("Codex", limit.get("windowDurationMins"), limit["usedPercent"],
                       limit.get("resetsAt"), options, words) for limit in periods]


SERVICES = {"claude": ("Claude", read_claude), "codex": ("Codex", read_codex)}


def read_limits(options, words):
    """Ask every chosen service; one that does not answer gets a dash."""
    items, failed = [], []
    services = dict.fromkeys(options.services)      # each one once
    for service in services:
        name, read = SERVICES[service]
        try:
            items += read(options, words)
        except (OSError, ValueError, KeyError, TypeError, AttributeError,
                OverflowError) as error:
            logger.warning("No limits from {}: {}", service, error)
            failed.append(service)
            items.append(limit_item(name, None, None, None, options, words))
    if len(failed) == len(services):
        raise ValueError("no service answered")
    return items


def encode(data):
    """Compact UTF-8 JSON that fits the panel's limit."""
    body = json.dumps(data, ensure_ascii=False, separators=(",", ":")).encode("utf-8")
    if len(body) > MAX_BYTES:
        raise ValueError(f"the text is {len(body)} bytes, the panel takes {MAX_BYTES}")
    return body


class NoRedirect(urllib.request.HTTPRedirectHandler):
    """Refuses to go on to another address: the values would be lost there."""

    def redirect_request(self, *_):
        """Without a new request the answer counts as an error."""
        return None


def send(options, body):
    """Post the text to the panel or the Hub; an exception when it is refused."""
    # Both are in the home network: never go through a proxy.
    handlers = [urllib.request.ProxyHandler({}), NoRedirect]
    headers = {"Content-Type": "application/json"}
    password = ""
    if options.hub:
        url = options.hub
        headers["Authorization"] = "Bearer " + os.environ.get("USP_HUB_VALUES_KEY", "")
    else:
        url = options.panel.rstrip("/") + "/api/widgets"
        password = os.environ.get("PANEL_PASSWORD", "")
    if password:
        keys = urllib.request.HTTPPasswordMgrWithDefaultRealm()
        keys.add_password(None, url, "admin", password)
        handlers.append(urllib.request.HTTPDigestAuthHandler(keys))
    request = urllib.request.Request(url, data=body, headers=headers)
    with urllib.request.build_opener(*handlers).open(request, timeout=PANEL_WAIT):
        pass


def arguments(argv):
    """Read the command line."""
    parser = argparse.ArgumentParser(
        description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("services", nargs="+", choices=sorted(SERVICES),
                        help="whose limits to show")
    where = parser.add_mutually_exclusive_group(required=True)
    where.add_argument("--panel", help="address of the panel, such as http://192.168.1.50")
    where.add_argument("--hub", help="address of the source in USP Hub, such as "
                                     "http://192.168.1.5:8080/api/values/ai")
    where.add_argument("--show", action="store_true", help="print the text, send nothing")
    parser.add_argument("--layout", choices=("cards", "rows"), default="cards",
                        help="cards: large numbers with bars (default); "
                             "rows: also when each limit starts again")
    parser.add_argument("--title", help="title of the screen")
    parser.add_argument("--lang", choices=sorted(WORDS), default="uk",
                        help="language of the words on the screen (default: uk)")
    return parser.parse_args(argv)


def screen(options):
    """Ask the services and make the text for the panel."""
    words = WORDS[options.lang]
    return encode({"title": options.title or words["title"], "ttl": TTL, "keep": KEEP,
                   "layout": options.layout, "items": read_limits(options, words)})


def main(argv=None):
    """Read the limits once and send or print them; 0 when all went well."""
    options = arguments(argv)
    try:
        body = screen(options)
        if options.show:
            print(body.decode("utf-8"))
            return 0
        send(options, body)
    except urllib.error.HTTPError as error:
        logger.error("The values were refused: {} {}", error.code,
                     error.read(200).decode("utf-8", "replace"))
        return 1
    except (OSError, ValueError) as error:
        logger.error("The limits were not sent: {}", error)
        return 1
    logger.info("The limits were sent")
    return 0


if __name__ == "__main__":
    sys.exit(main())
