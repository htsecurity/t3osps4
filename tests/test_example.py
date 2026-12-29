"""The panel for real, on an invented console: what is in its /proc and /sys has to come out in /api/stats."""
import http.client
import json
import re
import subprocess
import sys
import tempfile
import time
import unittest
import urllib.parse

from tests.browser import Phone, find_browser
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

    def enter(self):
        self.wait_for(lambda: self.ask("GET", "/health")[0] == 200, START_WITHIN)
        form = {"Origin": f"http://127.0.0.1:{PORT}", "Content-Type": "application/x-www-form-urlencoded"}
        _, headers, _ = self.ask("POST", "/login", urllib.parse.urlencode({"code": CODE}), form)
        return {"Cookie": re.match(r"[^;]+", headers["Set-Cookie"])[0]}

    def open_on_a_phone(self, session, **settings):
        folder = tempfile.TemporaryDirectory(ignore_cleanup_errors=True)   # the browser may still be writing
        self.addCleanup(folder.cleanup)
        phone = Phone(find_browser(), folder.name, **settings)
        self.addCleanup(phone.close)
        name, value = session["Cookie"].split("=", 1)
        phone.ask("Network.setCookie", name=name, value=value, url=f"http://127.0.0.1:{PORT}")
        phone.ask("Page.navigate", url=f"http://127.0.0.1:{PORT}/stats")
        self.wait_for(lambda: phone.value("document.body?.dataset.view === 'live'"), 20)
        return phone

    def test_the_numbers_of_the_console_reach_the_page(self):
        session = self.enter()
        self.assertEqual(self.ask("GET", "/api/stats")[0], 401)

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

    @unittest.skipUnless(find_browser(), "needs Chrome")
    def test_a_tap_leaves_the_mark_where_the_finger_was(self):
        phone = self.open_on_a_phone(self.enter())
        chart = "document.querySelector('[data-chart=cpu]')"
        newest = lambda: int(phone.value(f"{chart}.getAttribute('aria-valuemax')") or 0)
        marked = lambda: phone.value(f"{chart}.querySelector('.tip').hidden ? null : Number({chart}.getAttribute('aria-valuenow'))")
        self.wait_for(lambda: newest() >= 3, 30)
        middle = lambda element: phone.value(f"(({{ x, y, width, height }}) => [x + width / 2, y + height / 2])({element}.getBoundingClientRect())")
        inside, outside = middle(chart), middle("document.querySelector('h1')")

        # The charts have just begun, and all their points are near the right edge: the middle is nearest to the oldest one.
        phone.finger(inside)
        self.assertEqual(marked(), 0)
        time.sleep(3)   # the page has drawn it again
        self.assertEqual(marked(), 0)
        phone.finger(outside)
        self.assertIsNone(marked(), "a tap outside takes it away")

        phone.mouse(*inside)
        self.assertEqual(marked(), 0)
        phone.mouse(*outside)
        self.assertIsNone(marked(), "a mouse takes its mark with it")

        phone.finger(inside, *((inside[0], inside[1] - step) for step in range(20, 200, 20)))
        self.assertGreater(phone.value("scrollY"), 0)
        self.assertIsNone(marked(), "the finger was moving the page")

    @unittest.skipUnless(find_browser(), "needs Chrome")
    def test_a_name_is_never_under_its_number(self):
        phone = self.open_on_a_phone(self.enter(), language="es")   # it has the longest name
        phone.value("""{
            const real = window.fetch;
            window.fetch = async (...question) => {
                const stats = await (await real(...question)).json();
                return Response.json({ ...stats, now: { ...stats.now, cpu: 100, gpu: 100, temperature: 88 } });
            };
        }""")
        self.wait_for(lambda: phone.value("document.getElementById('cpu').textContent").startswith("100"), 10)
        for size in range(16, 41, 2):
            phone.letters(size)
            under = phone.value("""[...document.querySelectorAll(".reading")].filter((reading) => {
                const [name, number] = ["h2", ".figure"].map((part) => {
                    const range = document.createRange();
                    range.selectNodeContents(reading.querySelector(part));
                    return range.getBoundingClientRect();
                });
                return (name.right > number.left && name.bottom > number.top) || number.right > innerWidth;
            }).map((reading) => reading.querySelector("h2").textContent)""")
            self.assertEqual(under, [], f"with letters of {size}")


if __name__ == "__main__":
    unittest.main()
