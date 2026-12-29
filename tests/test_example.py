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
CHART = "document.querySelector('[data-chart=cpu]')"
# Five full minutes in the shape that the panel sends, at the moment that the test says in window.at.
FULL_CHARTS = """{
    const real = window.fetch;
    window.at = 1000;
    window.fetch = async (...question) => {
        const stats = await (await real(...question)).json();
        const history = Array.from({ length: 151 }, (_, index) => {
            const t = window.at - 301 + 2 * index;
            return { t, cpu: t % 100, gpu: 20, temperature: 50, memory: 40, down: 0, up: 0, read: 0, write: 0 };
        });
        return Response.json({ ...stats, at: window.at, span: 300, interval: 2, history });
    };
}"""

# Numbers as wide as they get, and an uptime that is short enough to fit beside the title.
FULL_NUMBERS = """{
    const real = window.fetch;
    const most = { cpu: 100, gpu: 100, temperature: 88, memory: 88, down: 88.8e6, up: 88.8e6, read: 88.8e6, write: 88.8e6 };
    window.fetch = async (...question) => {
        const stats = await (await real(...question)).json();
        const history = stats.history.map((point) => ({ ...point, ...most }));
        return Response.json({ ...stats, history, now: { ...stats.now, ...most }, uptime_seconds: 5 * 3600 });
    };
}"""
# The charts whose top of the scale is on the chart, or on the letters of a text. A line of text has air over and under them.
COVERED = """[...document.querySelectorAll(".chart-top")].filter((top) => {
    const label = top.getBoundingClientRect();
    if (label.bottom > top.parentElement.getBoundingClientRect().top + 0.5) return true;
    const texts = document.createTreeWalker(document.querySelector("main"), NodeFilter.SHOW_TEXT);
    while (texts.nextNode()) {
        const text = texts.currentNode;
        if (!text.data.trim() || top.contains(text)) continue;
        const range = document.createRange();
        range.selectNodeContents(text);
        const half = 0.4 * parseFloat(getComputedStyle(text.parentElement).fontSize);
        for (const { left, right, top: over, bottom: under } of range.getClientRects()) {
            const middle = (over + under) / 2;
            if (left < label.right && right > label.left && middle - half < label.bottom && middle + half > label.top) return true;
        }
    }
    return false;
}).map((top) => top.parentElement.dataset.chart)"""


def middle(phone, element):
    return phone.value(f"(({{ x, y, width, height }}) => [x + width / 2, y + height / 2])({element}.getBoundingClientRect())")


def marked_on(phone):
    """The number of the point with the mark, from the oldest one, or None."""
    return phone.value(f"{CHART}.querySelector('.tip').hidden ? null : Number({CHART}.getAttribute('aria-valuenow'))")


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

    def open_with_full_charts(self):
        phone = self.open_on_a_phone(self.enter())
        phone.value(FULL_CHARTS)
        self.wait_for(lambda: phone.value(f"{CHART}.getAttribute('aria-valuemax')") == "149", 10)
        return phone

    def later(self, phone, seconds):
        """The answer of some seconds later, now."""
        phone.value(f"{CHART}.querySelector('svg').firstElementChild.id = 'before'; window.at += {seconds}; dispatchEvent(new Event('online'))")
        self.wait_for(lambda: not phone.value("Boolean(document.getElementById('before'))"), 10)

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
        newest = lambda: int(phone.value(f"{CHART}.getAttribute('aria-valuemax')") or 0)
        marked = lambda: marked_on(phone)
        self.wait_for(lambda: newest() >= 3, 30)
        inside, outside = middle(phone, CHART), middle(phone, "document.querySelector('h1')")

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
    def test_coming_back_from_another_app_puts_no_mark(self):
        phone = self.open_with_full_charts()
        phone.finger(middle(phone, CHART))
        self.assertEqual(marked_on(phone), 74)
        phone.window("minimized")
        self.wait_for(lambda: not phone.value("document.hasFocus()"), 10)
        phone.window("normal")
        self.wait_for(lambda: phone.value("document.hasFocus()"), 10)
        self.assertTrue(phone.value(f"document.activeElement === {CHART}"), "the browser gives the focus back to the chart")
        self.assertIsNone(marked_on(phone))

        phone.value("document.querySelector('.way-home').focus()")
        phone.key("Tab", 9)
        self.assertEqual(marked_on(phone), 149, "the keyboard starts at the newest measure")

    @unittest.skipUnless(find_browser(), "needs Chrome")
    def test_a_mark_goes_away_with_its_measure(self):
        phone = self.open_with_full_charts()
        words = lambda: phone.value(f"{CHART}.getAttribute('aria-valuetext')").split()[-1]
        phone.finger(middle(phone, CHART))
        value = words()
        self.later(phone, 140)
        self.assertEqual((marked_on(phone), words()), (4, value), "the same measure, now near the left edge")
        self.later(phone, 20)
        self.assertIsNone(marked_on(phone), "it is older than what the chart shows")

        # The keyboard keeps its place: the oldest measure is where Home goes, and the arrows go on from there.
        phone.key("Home", 36)
        self.later(phone, 2)
        self.assertEqual(marked_on(phone), 0)
        phone.key("ArrowRight", 39)
        self.assertEqual(marked_on(phone), 1)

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

    @unittest.skipUnless(find_browser(), "needs Chrome")
    def test_the_top_of_a_scale_covers_nothing(self):
        phone = self.open_on_a_phone(self.enter())
        phone.value(FULL_NUMBERS)
        self.wait_for(lambda: phone.value("document.querySelector('[data-chart=disk] .chart-top').textContent").startswith("100"), 10)
        for size in range(16, 41, 2):
            phone.letters(size)
            self.assertEqual(phone.value(COVERED), [], f"with letters of {size}")

    @unittest.skipUnless(find_browser(), "needs Chrome")
    def test_the_uptime_has_its_own_line(self):
        phone = self.open_on_a_phone(self.enter())
        phone.value(FULL_NUMBERS)
        self.wait_for(lambda: "5 hours" in phone.value("document.getElementById('uptime').textContent"), 10)
        self.assertTrue(phone.value("document.getElementById('uptime').getBoundingClientRect().top >= document.querySelector('h1').getBoundingClientRect().bottom"))


if __name__ == "__main__":
    unittest.main()
