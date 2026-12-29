"""The panel for real, on an invented console: what is in its /proc and /sys has to come out in /api/stats."""
import http.client
import json
import re
import subprocess
import sys
import time
import unittest
import urllib.parse

from tests.example_console import CODE, CORES, KIB_OF_MEMORY
from tests.helpers import REPO, missing

START_WITHIN = 180   # seconds: it builds the panel first
PORT = 8098


@unittest.skipIf(missing("go"), "needs go")
class ExampleTest(unittest.TestCase):
    def setUp(self):
        self.console = subprocess.Popen([sys.executable, "-m", "tests.example_console", "--port", str(PORT)], cwd=REPO,
                                        stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        self.addCleanup(self.console.wait)
        self.addCleanup(self.console.terminate)

    def ask(self, method, path, body=None, headers=None):
        connection = http.client.HTTPConnection("127.0.0.1", PORT, timeout=5)
        self.addCleanup(connection.close)
        connection.request(method, path, body, headers or {})
        answer = connection.getresponse()
        return answer.status, answer.headers, answer.read()

    def wait_for(self, question, seconds):
        end = time.monotonic() + seconds
        while time.monotonic() < end:
            self.assertIsNone(self.console.poll(), "it has ended")
            try:
                if found := question():
                    return found
            except OSError:
                pass   # the panel has not started yet
            time.sleep(0.5)
        self.fail("it took too long")

    def test_the_numbers_of_the_console_reach_the_page(self):
        self.wait_for(lambda: self.ask("GET", "/health")[0] == 200, START_WITHIN)
        self.assertEqual(self.ask("GET", "/api/stats")[0], 401)
        form = {"Origin": f"http://127.0.0.1:{PORT}", "Content-Type": "application/x-www-form-urlencoded"}
        _, headers, _ = self.ask("POST", "/login", urllib.parse.urlencode({"code": CODE}), form)
        session = {"Cookie": re.match(r"[^;]+", headers["Set-Cookie"])[0]}

        def complete():
            stats = json.loads(self.ask("GET", "/api/stats", headers=session)[2])
            return stats if stats["programs"] and stats["now"] else None
        stats = self.wait_for(complete, 20)
        for name, value in stats["now"].items():
            if name != "gpu" or sys.platform != "linux":   # there it would have to be a real chip
                self.assertIsNotNone(value, name)
        self.assertEqual(len(stats["cores"]), CORES)
        self.assertEqual(stats["memory"]["total"], KIB_OF_MEMORY * 1024)
        self.assertIn(("claude", 2), {(p["name"], p["count"]) for p in stats["programs"]})
        self.assertIn("a (strange) name", {p["name"] for p in stats["programs"]})


if __name__ == "__main__":
    unittest.main()
