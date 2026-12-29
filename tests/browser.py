"""A real browser without a window, for what only a browser can answer: what a finger does on the page.

It speaks to Chrome through two pipes (--remote-debugging-pipe), so it needs nothing but Chrome."""
import json
import os
import select
import shutil
import subprocess

NAMES = ("google-chrome", "chromium", "chromium-browser", "chrome-headless-shell")
ANSWER_WITHIN = 30   # seconds


def find_browser():
    """CHROME can say where it is."""
    return os.environ.get("CHROME") or next(filter(None, map(shutil.which, NAMES)), None)


class Phone:
    """A page of 390 x 844 that is touched."""

    def __init__(self, program, folder, language="en"):
        theirs, self.orders = os.pipe()
        self.answers, back = os.pipe()

        def as_chrome_wants():
            os.dup2(theirs, 3)
            os.dup2(back, 4)
        self.process = subprocess.Popen(
            [program, "--headless", "--remote-debugging-pipe", "--no-first-run", "--use-mock-keychain",   # or a Mac asks for a password
             f"--user-data-dir={folder}", "about:blank"],
            preexec_fn=as_chrome_wants, pass_fds=(3, 4, theirs, back), stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        os.close(theirs)
        os.close(back)
        self.unread, self.count, self.session = b"", 0, None
        target = self.ask("Target.createTarget", url="about:blank")["targetId"]
        self.session = self.ask("Target.attachToTarget", targetId=target, flatten=True)["sessionId"]
        self.ask("Emulation.setDeviceMetricsOverride", width=390, height=844, deviceScaleFactor=1, mobile=True)
        self.ask("Emulation.setTouchEmulationEnabled", enabled=True)
        self.ask("Network.enable")   # or the next order is accepted and does nothing
        self.ask("Network.setExtraHTTPHeaders", headers={"Accept-Language": language})

    def close(self):
        self.process.terminate()
        self.process.wait()
        os.close(self.orders)
        os.close(self.answers)

    def ask(self, method, **params):
        self.count += 1
        order = {"id": self.count, "method": method, "params": params} | ({"sessionId": self.session} if self.session else {})
        os.write(self.orders, json.dumps(order).encode() + b"\0")
        while True:
            answer = self.read()
            if answer.get("id") == self.count:
                if "error" in answer:
                    raise RuntimeError(f"{method}: {answer['error']}")
                return answer["result"]

    def read(self):
        while b"\0" not in self.unread:
            if not select.select([self.answers], [], [], ANSWER_WITHIN)[0]:
                raise TimeoutError("the browser does not answer")
            piece = os.read(self.answers, 1 << 16)
            if not piece:
                raise RuntimeError("the browser has ended")
            self.unread += piece
        first, self.unread = self.unread.split(b"\0", 1)
        return json.loads(first)

    def value(self, script):
        answer = self.ask("Runtime.evaluate", expression=script, returnByValue=True)
        if "exceptionDetails" in answer:
            raise RuntimeError(f"{script}: {answer['exceptionDetails']}")
        return answer["result"].get("value")

    def letters(self, size):
        """The text size in the settings of the phone. The usual one is 16."""
        self.ask("Page.setFontSizes", fontSizes={"standard": size})

    def finger(self, *points):
        """Goes down on the first point, along the others, and up."""
        for number, (x, y) in enumerate(points):
            self.ask("Input.dispatchTouchEvent", type="touchMove" if number else "touchStart", touchPoints=[{"x": x, "y": y}])
        self.ask("Input.dispatchTouchEvent", type="touchEnd", touchPoints=[])

    def mouse(self, x, y):
        self.ask("Input.dispatchMouseEvent", type="mouseMoved", x=x, y=y)

    def key(self, name, code):
        for kind in ("rawKeyDown", "keyUp"):
            self.ask("Input.dispatchKeyEvent", type=kind, key=name, windowsVirtualKeyCode=code)

    def window(self, state):
        """"minimized" takes the focus from the page, as going to another app does. "normal" gives it back."""
        number = self.ask("Browser.getWindowForTarget")["windowId"]
        self.ask("Browser.setWindowBounds", windowId=number, bounds={"windowState": state})
