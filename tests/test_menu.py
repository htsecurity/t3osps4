"""ps4-menu and ps4-status: what they say about the disks, for each word that the guard can leave."""
import os
import pathlib
import select
import subprocess
import tempfile
import time
import unittest

from tests.helpers import prepared, write

SECONDS = 20   # for one drawing of the menu


class DisksTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.temporary = pathlib.Path(temporary.name)
        self.root = self.temporary / "root"
        write(self.root / "etc/ps4-server/config", "PS4_LANGUAGE='en'\n")
        self.word = self.root / "run/ps4-server/disk-guard"
        self.menu, self.status = (prepared(f"server/files/usr/local/bin/{name}", self.root, self.temporary) for name in ("ps4-menu", "ps4-status"))

    def set_word(self, word):
        """None: installed, but it left no word. "": not even installed."""
        guard = self.root / "usr/local/sbin/ps4-disk-guard"
        for path in (self.word, guard):
            path.unlink(missing_ok=True)
        if word != "":
            write(guard, "")
        if word:
            write(self.word, word + "\n")

    def status_says(self):
        out = subprocess.run([self.status], capture_output=True, text=True).stdout
        return next(line for line in out.splitlines() if "Other disks" in line)

    def menu_says(self):
        """The first drawing of the menu. Nobody presses a key."""
        shown, until = b"", time.monotonic() + SECONDS
        with subprocess.Popen([self.menu], stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, env={**os.environ, "TERM": "linux"}) as menu:
            while b" Information" not in shown and time.monotonic() < until and select.select([menu.stdout], [], [], SECONDS)[0]:
                shown += os.read(menu.stdout.fileno(), 65536)
            menu.kill()
        self.assertIn(b" Information", shown)
        return shown.decode()

    def test_only_a_guard_that_finished_well_is_quiet(self):
        for word, careful, said in (("locked", False, "read-only, except removable USB sticks"), ("partial", True, "NOT ALL PROTECTED"),
                                    ("unknown", True, "NOT ALL PROTECTED"), (None, True, "PERHAPS NOT PROTECTED"), ("", False, "The disk guard is not installed")):
            with self.subTest(word):
                self.set_word(word)
                self.assertIn(said, self.status_says())
                self.assertEqual("Careful: not every disk" in self.menu_says(), careful)


if __name__ == "__main__":
    unittest.main()
