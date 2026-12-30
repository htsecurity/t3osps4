"""ps4-fan-guard, on invented /sys and /proc folders. Its looks and its calm are shorter here than on a console."""
import os
import pathlib
import re
import signal
import subprocess
import sys
import tempfile
import time
import unittest

from tests.helpers import REPO, load, write
from tests.test_light_fan import Console

GUARD = "server/files/usr/local/sbin/ps4-fan-guard"
UNITS = REPO / "server/files/etc/systemd/system"
STEP, CALM = 0.05, 1   # seconds
NOT_YET = 0.4          # seconds: many looks, and less than CALM
PATIENCE = 10          # seconds, for a busy computer


class GuardTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = pathlib.Path(temporary.name)
        self.log, self.process = self.root / "journal", None
        self.addCleanup(self.kill)
        self.put("sys/class/hwmon/hwmon0/name", "k10temp\n")
        self.put("sys/class/hwmon/hwmon1/name", "ps4_fan\n")
        self.heat(62)
        self.target(75)
        self.choose("normal")
        self.memory(60, 90)
        self.stalled(0)

    # The console

    def put(self, path, text):
        """Changes the file in its place: the guard has it open, and must never see it empty."""
        path = self.root / path
        path.parent.mkdir(parents=True, exist_ok=True)
        file = os.open(path, os.O_RDWR | os.O_CREAT, 0o644)
        os.pwrite(file, text.encode(), 0)
        os.ftruncate(file, len(text))
        os.close(file)

    def heat(self, celsius):
        self.put("sys/class/hwmon/hwmon0/temp1_input", f"{celsius}000\n")

    def target(self, celsius):
        self.put("sys/class/hwmon/hwmon1/temp1_crit", f"{celsius}000\n")

    def choose(self, mode):
        self.put("var/lib/ps4-server/fan", f"{mode}\n")

    def memory(self, available, swap):   # percent
        self.put("proc/meminfo", f"MemTotal: 8000000 kB\nMemFree: 1 kB\nMemAvailable: {available * 80000} kB\n"
                                 f"SwapTotal: 4000000 kB\nSwapFree: {swap * 40000} kB\n")

    def stalled(self, percent):
        self.put("proc/pressure/memory", f"some avg10=9.00 avg60=0.00 avg300=0.00 total=1\nfull avg10={percent:.2f} avg60=0.00 avg300=0.00 total=1\n")

    def fan(self):
        return int((self.root / "sys/class/hwmon/hwmon1/temp1_crit").read_text().split()[0]) // 1000

    # The guard

    def start(self, calm=CALM):
        environment = {"PS4_ROOT": str(self.root), "PS4_STEP": str(STEP), "PS4_CALM": str(calm)}
        with open(self.log, "w") as log:
            self.process = subprocess.Popen([sys.executable, "-I", REPO / GUARD], env=environment, stdout=log, stderr=log)
        self.wait(lambda: "Watching" in self.log.read_text())

    def kill(self):
        if self.process and self.process.poll() is None:
            self.process.kill()
            self.process.wait()

    def close(self):
        """As systemd does. Returns what the guard said."""
        self.process.send_signal(signal.SIGTERM)
        self.assertEqual(self.process.wait(PATIENCE), 0)
        return self.log.read_text()

    def wait(self, condition):
        end = time.monotonic() + PATIENCE
        while not condition():
            self.assertLess(time.monotonic(), end, f"the fan is at {self.fan()}. {self.log.read_text()}")
            time.sleep(0.02)

    def assert_goes_to(self, celsius):
        self.wait(lambda: self.fan() == celsius)

    def assert_stays_at(self, celsius, seconds=NOT_YET):
        time.sleep(seconds)
        self.assertEqual(self.fan(), celsius)

    def test_calm_changes_nothing(self):
        self.start()
        self.assert_stays_at(75)
        self.close()
        self.assertEqual(self.fan(), 75)

    def test_heat_and_back(self):
        self.start()
        self.heat(79)
        self.assert_goes_to(60)
        self.heat(66)
        self.assert_stays_at(60)
        self.assert_goes_to(75)
        self.assertIn("Fan to its maximum: heat, 79 °C\n", self.close())

    def test_a_higher_target_set_by_hand_is_not_danger(self):
        self.target(80)
        self.heat(81)
        self.start()
        self.assert_stays_at(80)
        self.heat(83)
        self.assert_goes_to(60)
        self.heat(70)
        self.assert_goes_to(75)   # what the owner chose in the panel

    def test_a_target_changed_when_it_was_warm_is_noticed(self):
        self.heat(74)
        self.start()
        self.target(80)
        self.heat(79)
        self.assert_stays_at(80)

    def test_memory(self):
        self.start()
        self.memory(8, 60)
        self.assert_stays_at(75)
        self.memory(8, 10)
        self.assert_goes_to(60)
        self.memory(12, 10)   # no longer in danger, but not calm either
        self.assert_stays_at(60, CALM * 1.5)
        self.memory(12, 90)
        self.assert_goes_to(75)

    def test_almost_no_memory_left_is_enough(self):
        self.start()
        self.memory(3, 90)
        self.assert_goes_to(60)

    def test_waiting_for_memory_and_closing_in_danger_leaves_the_maximum(self):
        self.start()
        self.stalled(35)
        self.assert_goes_to(60)
        self.assertIn("waits for memory 35 % of the time", self.close())
        self.assertEqual(self.fan(), 60)

    def test_a_linux_that_stumbles(self):
        self.start(calm=60)
        self.process.send_signal(signal.SIGSTOP)
        time.sleep(5.4)
        self.process.send_signal(signal.SIGCONT)
        self.assert_goes_to(60)
        self.assertIn("Linux stumbles", self.close())

    def test_a_freeze_keeps_the_maximum(self):
        self.start()
        self.memory(3, 2)
        self.assert_goes_to(60)
        self.kill()
        self.assert_stays_at(60)

    def test_one_killed_in_the_middle_is_finished_by_the_next(self):
        self.start()
        self.memory(3, 2)
        self.assert_goes_to(60)
        self.kill()
        self.memory(50, 90)
        self.start()
        self.assert_goes_to(75)

    def test_a_choice_made_in_calm_is_the_one_that_comes_back(self):
        self.start()
        self.choose("cool")
        self.target(68)
        self.assert_stays_at(68)
        self.memory(3, 2)
        self.assert_goes_to(60)
        self.memory(50, 90)
        self.assert_goes_to(68)

    def test_a_kernel_that_does_not_measure_the_waits(self):
        (self.root / "proc/pressure/memory").unlink()
        self.start()
        self.memory(6, 70)
        self.assert_stays_at(75)
        self.memory(6, 45)
        self.assert_goes_to(60)
        self.assertIn("does not measure the waits", self.close())

    def test_waits_that_cannot_be_read_hide_nothing_else(self):
        """Some kernels show the file and refuse to read it. A folder does the same here."""
        (self.root / "proc/pressure/memory").unlink()
        (self.root / "proc/pressure/memory").mkdir()
        self.start(calm=0.2)
        self.memory(6, 45)
        self.assert_goes_to(60)
        self.memory(60, 90)
        self.assert_goes_to(75)
        self.heat(95)
        self.assert_goes_to(60)
        self.assertIn("does not measure the waits", self.close())

    def test_memory_that_cannot_be_read_does_not_hide_the_heat(self):
        self.start()
        self.put("proc/meminfo", "")
        self.heat(95)
        self.assert_goes_to(60)
        self.assert_stays_at(60)
        self.assertEqual(self.close().count("The memory cannot be read"), 1)   # not at each look

    def test_only_real_readings_count_as_calm(self):
        for what, lose, find in (("memory", lambda: self.put("proc/meminfo", ""), lambda: self.memory(60, 90)),
                                 ("temperature", lambda: self.put("sys/class/hwmon/hwmon0/temp1_input", ""), lambda: self.heat(62))):
            with self.subTest(what):
                self.start()
                self.heat(95)
                self.assert_goes_to(60)
                lose()
                if what == "memory":
                    self.heat(62)
                self.assert_stays_at(60, CALM * 1.5)
                find()
                self.assert_stays_at(60)
                self.assert_goes_to(75)
                self.assertIn(f"The {what} cannot be read", self.close())

    def test_without_a_temperature_it_says_so_and_watches_the_memory(self):
        self.put("sys/class/hwmon/hwmon0/name", "other\n")
        self.start()
        self.memory(3, 90)
        self.assert_goes_to(60)
        self.memory(60, 90)
        self.assert_goes_to(75)
        self.assertIn("does not show the temperature", self.close())

    def test_without_swap_it_does_not_speak_of_it_as_if_it_were_there(self):
        (self.root / "proc/pressure/memory").unlink()
        self.put("proc/meminfo", "MemTotal: 100 kB\nMemAvailable: 6 kB\nSwapTotal: 0 kB\nSwapFree: 0 kB\n")
        self.start()
        self.assert_stays_at(75)
        self.put("proc/meminfo", "MemTotal: 100 kB\nMemAvailable: 4 kB\nSwapTotal: 0 kB\nSwapFree: 0 kB\n")
        self.assert_goes_to(60)
        said = self.close()
        self.assertIn("without swap, with less than 5 % of the memory left\n", said)
        self.assertIn("Fan to its maximum: memory almost full, 4 % left\n", said)

    def test_a_saved_choice_that_is_nonsense_is_the_factory_one(self):
        (self.root / "var/lib/ps4-server/fan").write_bytes(b"\xff\xfe\x80")
        self.start()
        self.memory(3, 2)
        self.assert_goes_to(60)
        self.memory(60, 90)
        self.assert_goes_to(75)
        self.close()

    def test_a_choice_made_in_the_middle_of_the_danger_waits_for_the_calm(self):
        self.start()
        self.memory(3, 2)
        self.assert_goes_to(60)
        self.choose("cool")   # as ps4-light-fan does it: the target, and the choice saved
        self.target(68)
        self.assert_goes_to(60)
        self.memory(60, 90)
        self.assert_goes_to(68)

    def test_without_a_driver_for_the_fan_it_ends_and_systemd_leaves_it(self):
        target = self.root / "sys/class/hwmon/hwmon1/temp1_crit"

        def check():
            done = subprocess.run([sys.executable, "-I", REPO / GUARD], env={"PS4_ROOT": str(self.root)}, capture_output=True, text=True, timeout=PATIENCE)
            self.assertEqual((done.returncode, done.stderr), (3, ""))
            self.assertIn("No fan found", done.stdout)
        if os.geteuid() != 0:   # root can open it here. In a real /sys it cannot
            with self.subTest("only for reading"):
                target.chmod(0o444)
                check()
        with self.subTest("no target"):
            target.unlink()
            check()
        with self.subTest("no driver"):
            self.put("sys/class/hwmon/hwmon1/name", "other\n")
            check()
        # Any other end, also a good one, would leave the console without its guard.
        unit = (UNITS / "ps4-fan-guard.service").read_text()
        for line in ("Restart=always", "SuccessExitStatus=3", "RestartPreventExitStatus=3", "WantedBy=multi-user.target"):
            self.assertIn(f"\n{line}\n", unit)


class WithTheFanTest(Console):
    def test_both_know_the_same_choices(self):
        guard = load(GUARD, "ps4_fan_guard")
        offered = re.search(r"light-fan fan (\S+)", self.run_program("--help")[1])[1].split("|")
        self.assertEqual(set(guard.CHOICES), set(offered))
        for mode, target in guard.CHOICES.items():
            self.assertEqual(self.run_program("fan", mode), (0, ""))
            self.assertEqual(self.fan.read_text(), f"{target}\n", mode)
        self.assertEqual(guard.MAXIMUM, min(guard.CHOICES.values()))
        write(self.fan, "60000\n")
        self.assertEqual(self.run_program("restore"), (0, ""))
        self.assertEqual(self.fan.read_text(), f"{guard.FACTORY}\n")

    def test_it_starts_after_the_fan_and_so_it_stops_before(self):
        unit = (UNITS / "ps4-fan-guard.service").read_text()
        self.assertIn("\nAfter=ps4-light-fan.service\n", unit)
        self.assertNotIn("DefaultDependencies=no", unit)   # with that, closing Linux would not stop the guard
        self.assertRegex((UNITS / "ps4-light-fan.service").read_text(), r"\nExecStop=.*ps4-light-fan restore\n")


if __name__ == "__main__":
    unittest.main()
