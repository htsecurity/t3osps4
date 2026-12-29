"""ps4-house-code and ps4-code: how the codes are made, and that the real panel takes them."""
import http.client
import os
import pathlib
import re
import shutil
import socket
import subprocess
import tempfile
import time
import unittest
import urllib.parse

from tests.helpers import REPO, fake_command, missing, mode_of, prepared, write

HOUSE = "fake-0001-0001"
CODE = r"[a-hjkmnp-z2-9]{4}(-[a-hjkmnp-z2-9]{4}){2}"
ADDRESS = "192.0.2.7"   # reserved for documentation


class CodesTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.temporary = pathlib.Path(temporary.name)
        self.root = self.temporary / "root"
        self.bin = self.temporary / "bin"
        self.environment = {**os.environ, "PATH": f"{self.bin}:{os.environ['PATH']}"}
        user = subprocess.run(["id", "-un"], capture_output=True, text=True, check=True).stdout.strip()
        write(self.root / "etc/ps4-server/config", f"PS4_USER='{user}'\n")

    def run_program(self, path):
        done = subprocess.run([path], capture_output=True, text=True, env=self.environment)
        return done.returncode, done.stdout, done.stderr


class HouseCodeTest(CodesTest):
    def setUp(self):
        super().setUp()
        self.program = prepared("server/files/usr/local/sbin/ps4-house-code", self.root, self.temporary)
        self.code = self.root / "var/lib/ps4-server/house-code"
        self.samba = self.temporary / "samba"
        fake_command(self.bin, "smbpasswd", f'cat >"{self.samba}"')

    def test_it_is_made_once_and_given_to_samba_at_every_start(self):
        self.assertEqual(self.run_program(self.program), (0, "", ""))
        first = self.code.read_text()
        self.assertRegex(first, f"^{CODE}\n$")
        self.assertEqual(mode_of(self.code), 0o640)
        self.assertEqual(mode_of(self.code.parent), 0o755)
        self.assertEqual(self.samba.read_text(), first * 2)
        self.samba.unlink()
        self.run_program(self.program)
        self.assertEqual((self.code.read_text(), self.samba.read_text()), (first, first * 2))

    def test_two_machines_get_different_codes(self):
        self.run_program(self.program)
        first = self.code.read_text()
        self.code.unlink()
        self.run_program(self.program)
        self.assertNotEqual(self.code.read_text(), first)

    def test_a_failure_of_samba_does_not_stop_the_panel(self):
        fake_command(self.bin, "smbpasswd", "exit 1")
        code, out, error = self.run_program(self.program)
        self.assertEqual((code, out, error), (0, "", "Samba did not accept the code\n"))
        self.assertTrue(self.code.exists())


@unittest.skipIf(missing("go", "curl"), "needs go and curl")
class TemporaryCodeTest(CodesTest):
    @classmethod
    def setUpClass(cls):
        cls.built = tempfile.mkdtemp()
        cls.addClassCleanup(shutil.rmtree, cls.built)
        subprocess.run(["go", "build", "-o", f"{cls.built}/ps4-panel", "."], cwd=REPO / "server/panel", check=True)

    def setUp(self):
        super().setUp()
        write(self.root / "proc/uptime", "1000.50 2000.00\n")
        (self.root / "run").mkdir()
        self.key = write(self.temporary / "key", HOUSE + "\n", 0o400)
        self.file = self.root / "run/ps4-code/code"
        fake_command(self.bin, "ip", f"echo '2: docker0 inet 192.0.2.99/24 x'\necho '3: enp0 inet {ADDRESS}/24 x'")
        for program in missing("sha256sum", "flock"):   # not on every Mac
            fake_command(self.bin, program, "shasum -a 256" if program == "sha256sum" else ":")
        with socket.socket() as s:
            s.bind(("127.0.0.1", 0))
            self.port = s.getsockname()[1]
        self.program = prepared("server/files/usr/local/sbin/ps4-code", self.root, self.temporary,
                                [("PANEL=http://localhost\n", f"PANEL=http://127.0.0.1:{self.port}\n")])
        self.log = open(self.temporary / "log", "w+")
        self.addCleanup(self.log.close)
        self.start()
        self.addCleanup(self.stop)

    def start(self):
        self.panel = subprocess.Popen([f"{self.built}/ps4-panel", "-listen", f"127.0.0.1:{self.port}", "-key-file", self.key, "-temporary-code-file", self.file,
                                       "-request-file", self.temporary / "request", "-sessions-file", self.temporary / "sessions.json", "-root", self.root], stdout=self.log, stderr=self.log)
        self.wait_for_panel()

    def wait_for_panel(self):
        deadline = time.monotonic() + 15
        while time.monotonic() < deadline:
            try:
                return self.get("/health")
            except OSError:
                time.sleep(0.05)
        self.fail("the panel does not start")

    def stop(self):
        self.panel.kill()
        self.panel.wait()

    def ask(self, method, path, body=None, cookie=None, origin=None):
        connection = http.client.HTTPConnection("127.0.0.1", self.port, timeout=10)
        self.addCleanup(connection.close)
        headers = {**({"Cookie": cookie} if cookie else {}), "Origin": origin or f"http://127.0.0.1:{self.port}"}
        connection.request(method, path, body, {**headers, "Content-Type": "application/x-www-form-urlencoded"} if body else headers)
        return connection.getresponse()

    def get(self, path, cookie=None):
        return self.ask("GET", path, cookie=cookie)

    def enter(self, code):
        return self.ask("POST", "/login", urllib.parse.urlencode({"code": code})).status

    def new_code(self):
        status, out, error = self.run_program(self.program)
        self.assertEqual((status, error), (0, ""))
        return re.search(rf"^Code:  ({CODE}) ", out, re.MULTILINE)[1], out

    def test_it_opens_the_panel_by_hand_and_by_link(self):
        code, out = self.new_code()
        self.assertIn(f"http://{ADDRESS}/login?code={code}\n", out)
        self.assertNotIn(HOUSE, out)
        self.assertIn("stays in for 12 hours at most", out)
        self.assertEqual(self.enter(code), 200)
        page = self.get(f"/login?code={code}")   # the link puts it in the field, and the person presses the button
        self.assertEqual((page.status, page.getheader("Set-Cookie")), (200, None))
        self.assertIn(f'value="{code}"', page.read().decode())
        answer = self.ask("POST", "/login", urllib.parse.urlencode({"code": code.upper().replace("-", " ")}))
        cookie = answer.getheader("Set-Cookie").split(";")[0]
        self.assertIn("Max-Age=43200", answer.getheader("Set-Cookie"))
        self.assertEqual(self.get("/api/status", cookie).status, 200)
        self.assertEqual(self.get("/api/status").status, 401)

    def test_trying_the_code_does_not_leave_a_session(self):
        self.new_code()
        self.assertFalse((self.temporary / "sessions.json").exists())
        self.assertEqual(self.enter(HOUSE), 200)
        saved = (self.temporary / "sessions.json").read_text()
        self.assertEqual(saved.count('"cookie"'), 1)
        self.assertNotIn(HOUSE, saved)

    def test_a_device_of_the_house_stays_in_after_a_restart_and_a_guest_does_not(self):
        def cookie(code):
            return self.ask("POST", "/login", urllib.parse.urlencode({"code": code})).getheader("Set-Cookie").split(";")[0]
        guest, house = cookie(self.new_code()[0]), cookie(HOUSE)
        self.stop()
        self.start()
        self.assertEqual([self.get("/api/status", c).status for c in (house, guest)], [200, 401])

    def test_its_file_says_nothing_to_whoever_reads_it(self):
        code, _ = self.new_code()
        text = self.file.read_text()
        self.assertRegex(text, r"^[0-9a-f]{64} 1600\n$")   # ten minutes after the uptime above
        self.assertNotIn(code.replace("-", ""), text)
        self.assertEqual((mode_of(self.file), mode_of(self.root / "run/ps4-code.lock")), (0o644, 0o600))
        self.log.seek(0)
        self.assertNotIn(code, self.log.read())

    def test_a_new_one_replaces_the_one_before_and_not_the_one_of_the_house(self):
        old, _ = self.new_code()
        new, _ = self.new_code()
        self.assertEqual([self.enter(old), self.enter(new), self.enter(HOUSE)], [401, 200, 200])

    def test_it_ends_after_ten_minutes(self):
        code, _ = self.new_code()
        write(self.root / "proc/uptime", "1599.00 1.0\n")
        self.assertEqual(self.enter(code), 200)
        write(self.root / "proc/uptime", "1600.00 1.0\n")
        self.assertEqual(self.enter(code), 401)

    def test_it_explains_itself_when_the_panel_has_had_too_many_wrong_codes(self):
        for _ in range(9):
            self.enter("wrong-code")
        status, out, error = self.run_program(self.program)
        self.assertEqual((status, out), (1, ""))
        self.assertIn("Wait a minute", error)

    def test_it_explains_itself_in_spanish_when_the_panel_is_stopped(self):
        self.stop()
        with open(self.root / "etc/ps4-server/config", "a") as f:
            f.write("PS4_LANGUAGE=es\n")
        status, out, error = self.run_program(self.program)
        self.assertEqual((status, out), (1, ""))
        self.assertIn("El panel no acepta el código", error)


if __name__ == "__main__":
    unittest.main()
