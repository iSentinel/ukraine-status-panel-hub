"""Host tests of tools/ai_limits_to_panel.py: made-up programs and a made-up panel."""
import io
import json
import os
import sys
import tempfile
import threading
import time
import unittest
from datetime import datetime
from http.server import BaseHTTPRequestHandler, HTTPServer
from pathlib import Path
from unittest import mock

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "tools"))
import ai_limits_to_panel as tool

# A made-up "claude" or "codex": it notes what it was asked, answers with the
# lines of the file "answer" and then waits, as the real ones do.
PROGRAM = """#!{python}
import pathlib, sys
folder = pathlib.Path(__file__).parent
with open(folder / "asked", "a") as asked:
    for _ in range({requests}):
        asked.write(sys.stdin.readline())
print((folder / "{name}.answer").read_text(), flush=True, end="")
sys.stdin.read()
"""


# A made-up "claude" that never stops writing messages about something else.
NOISY = """#!{python}
import os, pathlib, time
(pathlib.Path(__file__).parent / "process").write_text(str(os.getpid()))
while True:
    print('{{"type": "autocompact_state"}}', flush=True)
    time.sleep({pause})
"""


def claude_says(limits, **changes):
    """The lines of Claude Code: a message about something else, the answer."""
    answer = dict({"subtype": "success", "request_id": "1",
                   "response": {"rate_limits_available": bool(limits),
                                "rate_limits": limits}}, **changes)
    return [{"type": "autocompact_state"}, {"type": "control_response", "response": answer}]


def codex_says(primary, secondary=None):
    """The lines of "codex app-server": the start, a notice, the answer."""
    limits = {"limitId": "codex", "primary": primary, "secondary": secondary}
    return [{"id": 0, "result": {}}, {"method": "configWarning", "params": {}},
            {"id": 1, "result": {"rateLimits": limits, "rateLimitsByLimitId": None}}]


CLAUDE = claude_says({"five_hour": {"utilization": 28, "resets_at": "2027-01-01T10:00:00Z"},
                      "seven_day": {"utilization": 85.4, "resets_at": None}})
CODEX = codex_says({"usedPercent": 97, "windowDurationMins": 300, "resetsAt": 1798800000},
                   {"usedPercent": 100, "windowDurationMins": 10080, "resetsAt": 1799200000})


@unittest.skipIf(os.name == "nt", "the made-up programs need a Unix shell")
class AiTests(unittest.TestCase):
    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.folder = Path(folder.name)

    def install(self, name, lines):
        """Make the program `name` that answers with `lines`."""
        program = self.folder / name
        program.write_text(PROGRAM.format(python=sys.executable, name=name,
                                          requests=1 if name == "claude" else 3))
        program.chmod(0o755)
        text = "".join(json.dumps(line) + "\n" for line in lines)
        (self.folder / f"{name}.answer").write_text(text)

    def run_tool(self, *arguments):
        """Run the script with --show; returns its exit code, text and log."""
        with mock.patch.dict(os.environ, {"PATH": str(self.folder)}), \
                mock.patch("sys.stdout", new_callable=io.StringIO) as shown, \
                mock.patch.object(tool, "logger") as log:
            code = tool.main([*arguments, "--show", "--lang", "en"])
        return code, json.loads(shown.getvalue() or "null"), str(log.mock_calls)

    def values(self, *arguments):
        """The names, values and colours of a run that must succeed."""
        code, shown, _ = self.run_tool(*arguments)
        self.assertEqual(code, 0)
        return [(item["name"], item["v"], item.get("st")) for item in shown["items"]]

    def test_both_services(self):
        self.install("claude", CLAUDE)
        self.install("codex", CODEX)
        self.assertEqual(self.values("claude", "codex"), [
            ("Claude 5h", 72, None), ("Claude 7d", 15, "warn"),
            ("Codex 5h", 3, "bad"), ("Codex 7d", 0, "bad")])
        asked = [json.loads(line) for line in (self.folder / "asked").read_text().splitlines()]
        self.assertEqual(asked[0]["request"]["subtype"], "get_usage")
        self.assertEqual([line["method"] for line in asked[1:]],
                         ["initialize", "initialized", "account/rateLimits/read"])

    def test_service_named_twice_is_asked_once(self):
        self.install("claude", CLAUDE)
        self.assertEqual(len(self.values("claude", "claude")), 2)

    def test_text_fits_the_panel_in_every_language(self):
        self.install("claude", CLAUDE)
        self.install("codex", CODEX)
        for lang in tool.WORDS:
            for layout in ("cards", "rows"):
                _, shown, _ = self.run_tool("claude", "codex", "--layout", layout, "--lang", lang)
                self.assertEqual(shown["layout"], layout)
                self.assertLessEqual(len(shown["title"].encode()), 32)
                for item in shown["items"]:
                    self.assertLessEqual(len(item["name"].encode()), 24)
                    self.assertLessEqual(len(item["u"].encode()), 12)

    def test_one_limit_only(self):
        """Some subscriptions have only the limit for the week."""
        self.install("codex", codex_says({"usedPercent": 40, "windowDurationMins": 10080}))
        self.assertEqual(self.values("codex"), [("Codex 7d", 60, None)])

    def test_named_limit_of_codex_wins(self):
        lines = codex_says({"usedPercent": 1})
        lines[2]["result"]["rateLimitsByLimitId"] = {"codex": {"primary": {"usedPercent": 70}}}
        self.install("codex", lines)
        self.assertEqual(self.values("codex"), [("Codex", 30, None)])

    def test_not_known_is_not_zero(self):
        self.install("claude", claude_says({"five_hour": None, "seven_day": {"utilization": 0}}))
        self.assertEqual(self.values("claude"),
                         [("Claude 5h", None, None), ("Claude 7d", 100, None)])

    def test_one_service_fails(self):
        self.install("claude", CLAUDE)
        self.assertEqual(self.values("claude", "codex")[2:], [("Codex", None, None)])

    def test_impossible_numbers_of_one_service(self):
        """The other service is still shown."""
        self.install("claude", CLAUDE)
        for limit in ({"usedPercent": float("inf")}, {"usedPercent": float("nan")},
                      {"usedPercent": 1, "resetsAt": 1e300}):
            with self.subTest(limit):
                self.install("codex", codex_says(limit))
                code, shown, _ = self.run_tool("codex", "claude", "--layout", "rows")
                self.assertEqual((code, [item["v"] for item in shown["items"]]),
                                 (0, [None, 72, 15]))

    def test_no_service_answers(self):
        """Nothing is shown, so the panel keeps the last values as old ones."""
        failures = {"without a subscription": claude_says(None),
                    "refused": claude_says(None, subtype="error", error="unknown request"),
                    "silent": [], "another form": [{"type": "control_response"}]}
        for name, lines in failures.items():
            with self.subTest(name):
                self.install("claude", lines)
                with mock.patch.object(tool, "WAIT", 1):
                    code, shown, _ = self.run_tool("claude")
                self.assertEqual((code, shown), (1, None))

    def test_claude_gives_no_limits_for_a_while(self):
        """Seen after several requests in a row: the sign-in is not at fault."""
        for signed_in, advice in ((True, "just now"), (False, "claude auth login")):
            answer = {"rate_limits_available": signed_in, "rate_limits": None}
            self.install("claude", claude_says(None, response=answer))
            self.assertIn(advice, self.run_tool("claude")[2])

    def test_program_that_never_stops_writing(self):
        """Slow messages meet the time limit, fast ones the limit of size."""
        self.install("codex", CODEX)
        for pause, wait, reason in ((0.01, 1, "did not answer"), (0, 30, "wrote too much")):
            with self.subTest(reason):
                program = self.folder / "claude"
                program.write_text(NOISY.format(python=sys.executable, pause=pause))
                program.chmod(0o755)
                start = time.monotonic()
                with mock.patch.multiple(tool, WAIT=wait, MAX_OUTPUT=100_000):
                    code, shown, log = self.run_tool("claude", "codex")
                self.assertLess(time.monotonic() - start, 10)
                self.assertIn(reason, log)
                self.assertEqual((code, [item["v"] for item in shown["items"]]),
                                 (0, [None, 3, 0]))
                # The program is gone and so is the thread that read it.
                with self.assertRaises(ProcessLookupError):
                    os.kill(int((self.folder / "process").read_text()), 0)
                for thread in threading.enumerate():
                    if "read_lines" in thread.name:
                        thread.join(5)
                        self.assertFalse(thread.is_alive())

    def test_codex_is_not_signed_in(self):
        self.install("codex", [{"id": 1, "error": {"message": "authentication required"}}])
        code, _, log = self.run_tool("codex")
        self.assertEqual(code, 1)
        self.assertIn("authentication required", log)

    def test_start_of_the_next_period(self):
        """A time within a day, otherwise a date; both of this computer."""
        options, now = mock.Mock(layout="rows"), time.time()
        for after, form in ((3600, "%H:%M"), (3 * 86400, "%d.%m")):
            item = tool.limit_item("Claude", 300, 10, now + after, options, tool.WORDS["en"])
            self.assertEqual(item["u"], f"% to {datetime.fromtimestamp(now + after):{form}}")


class PanelTests(unittest.TestCase):
    """What is sent to the panel, and what happens when it refuses."""

    def send_to(self, status, where="--panel", page=""):
        """Send made-up limits to a panel or a Hub that answers with `status`."""
        seen, keys = [], []
        self.keys = keys

        class Panel(BaseHTTPRequestHandler):
            """Notes every text it gets."""

            def do_POST(self):
                body = self.rfile.read(int(self.headers["Content-Length"]))
                seen.append((self.path, json.loads(body)))
                keys.append(self.headers["Authorization"])
                self.answer(status)

            def do_GET(self):
                """What a followed redirect would ask for."""
                seen.append((self.path, None))
                self.answer(200)

            def answer(self, code):
                """An empty answer; a redirect names another page."""
                self.send_response(code)
                if code in (301, 302, 303, 307, 308):
                    self.send_header("Location", "/other")
                self.end_headers()

            def log_message(self, *_):
                """Write nothing."""

        items = [{"name": "Claude 7d", "v": 80, "u": "%", "d": 0}]
        with HTTPServer(("127.0.0.1", 0), Panel) as server, \
                mock.patch.object(tool, "read_limits", return_value=items), \
                mock.patch.object(tool, "logger"):
            threading.Thread(target=server.serve_forever, daemon=True).start()
            code = tool.main(["claude", where, f"http://127.0.0.1:{server.server_port}{page}"])
            server.shutdown()
        return code, seen

    def test_limits_reach_the_panel(self):
        code, seen = self.send_to(200)
        self.assertEqual((code, len(seen)), (0, 1))
        path, text = seen[0]
        self.assertEqual(path, "/api/widgets")
        self.assertEqual((text["layout"], text["ttl"], text["keep"]), ("cards", 900, 1800))
        self.assertEqual(text["items"][0]["v"], 80)

    def test_limits_reach_the_hub(self):
        with mock.patch.dict(os.environ, {"USP_HUB_VALUES_KEY": "made-up"}):
            code, seen = self.send_to(204, "--hub", "/api/values/ai")
        self.assertEqual((code, [path for path, _ in seen], self.keys),
                         (0, ["/api/values/ai"], ["Bearer made-up"]))

    def test_key_of_the_hub_does_not_go_to_a_panel(self):
        with mock.patch.dict(os.environ, {"USP_HUB_VALUES_KEY": "made-up"}):
            self.send_to(200)
        self.assertEqual(self.keys, [None])

    def test_panel_refuses(self):
        self.assertEqual(self.send_to(409)[0], 1)

    def test_redirect_is_not_a_success(self):
        for status in (301, 302, 303, 307, 308):
            with self.subTest(status):
                code, seen = self.send_to(status)
                self.assertEqual((code, [path for path, _ in seen]), (1, ["/api/widgets"]))

    def test_text_that_is_too_long_is_not_sent(self):
        with self.assertRaises(ValueError):
            tool.encode({"title": "x" * 600})


if __name__ == "__main__":
    unittest.main()
