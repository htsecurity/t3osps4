"""The screens of the agents against another account of the machine, with a real Xvnc.

It needs root, to become that other account, so it only runs when it is asked for:
  sudo PS4_KERNEL_TESTS=1 python3 -m unittest tests.test_screens_kernel
It opens one screen of its own, :98, and closes it.
"""
import os
import pathlib
import subprocess
import sys
import tempfile
import time
import unittest

from tests.helpers import load, missing

ASKED = os.environ.get("PS4_KERNEL_TESTS") == "1"
SCREEN = ":98"
SECONDS = 10
NOBODY = 65534   # an account that exists in every Linux


@unittest.skipUnless(ASKED and sys.platform == "linux" and os.geteuid() == 0, "needs root on Linux and PS4_KERNEL_TESTS=1")
@unittest.skipIf(missing("Xvnc", "xdpyinfo"), "needs tigervnc-standalone-server and x11-utils")
class OtherAccountTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.key = pathlib.Path(temporary.name) / "Xauthority"
        load("agents/files/usr/local/bin/t3os-space", "t3os_space_kernel").make_key(str(self.key))
        server = subprocess.Popen(["Xvnc", SCREEN, "-auth", str(self.key), "-localhost", "-rfbport", "5998", "-SecurityTypes", "None"],
                                  stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        self.addCleanup(server.wait)
        self.addCleanup(server.terminate)
        until = time.monotonic() + SECONDS
        while not self.opens(XAUTHORITY=str(self.key)):
            self.assertLess(time.monotonic(), until, "the screen did not start, or does not take its own key")
            time.sleep(0.2)

    def opens(self, user=None, **environment):
        return subprocess.run(["xdpyinfo", "-display", SCREEN], capture_output=True, user=user, group=user,
                              env={"PATH": os.environ["PATH"], "HOME": "/nonexistent", **environment}).returncode == 0

    def test_only_who_has_the_key_can_open_it(self):
        self.assertFalse(self.opens(user=NOBODY))
        self.assertFalse(self.opens(user=NOBODY, XAUTHORITY=str(self.key)))   # it cannot read it
        self.assertFalse(self.opens())   # not even the same account, without the key


if __name__ == "__main__":
    unittest.main()
