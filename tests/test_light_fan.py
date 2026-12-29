"""ps4-light-fan and ps4-request, on invented /sys and /run folders."""
import os
import pathlib
import subprocess
import tempfile
import threading
import unittest

from tests.helpers import fake_command, missing, mode_of, prepared, write

COLOURS = ("blue", "orange", "orange_white", "pink", "purple", "violet_blue", "white_blue", "white")
DEGREES = {"normal": 75000, "cool": 68000, "max": 60000}


class Console(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.temporary = pathlib.Path(temporary.name)
        self.root = self.temporary / "root"
        self.leds, self.hwmon = self.root / "sys/class/leds", self.root / "sys/class/hwmon"
        self.saved = self.root / "var/lib/ps4-server"
        for colour in COLOURS:
            write(self.led(colour), "0\n")
        write(self.hwmon / "hwmon0/name", "k10temp\n")
        write(self.hwmon / "hwmon0/temp1_crit", "99000\n")
        write(self.hwmon / "hwmon7/name", "ps4_fan\n")
        self.fan = write(self.hwmon / "hwmon7/temp1_crit", "75000\n")
        self.program = prepared("server/files/usr/local/sbin/ps4-light-fan", self.root, self.root / "usr/local/sbin")

    def led(self, colour):
        return self.leds / f"ps4:{colour}:status/brightness"

    def language(self, name):
        write(self.root / "etc/default/locale", f'LANG="{name}.UTF-8"\n')

    def run_program(self, *words):
        done = subprocess.run([self.program, *words], capture_output=True, text=True)
        return done.returncode, (done.stdout + done.stderr).strip()

    def lit(self):
        return [colour for colour in COLOURS if self.led(colour).read_text() == "255\n"]

    def save(self, light=None, fan=None):
        for name, word in (("light", light), ("fan", fan)):
            if word:
                write(self.saved / name, word + "\n")

    def saved_word(self, name):
        path = self.saved / name
        return path.read_text().strip() if path.exists() else None

    def everything(self):
        return {str(p.relative_to(self.root)): p.read_text() for p in self.root.rglob("*") if p.is_file()}

    def assert_untouched(self, before):
        self.assertEqual(self.everything(), before)

    def replace_with(self, path, device):
        path.unlink()
        path.symlink_to(device)


class LightFanTest(Console):
    def test_every_colour(self):
        for colour in ("blue", "white", "orange", "purple"):
            with self.subTest(colour):
                for other in COLOURS:
                    write(self.led(other), "0\n")
                self.assertEqual(self.run_program("light", colour), (0, ""))
                self.assertEqual((self.lit(), self.saved_word("light")), ([colour], colour))
        self.assertEqual(mode_of(self.saved / "light"), 0o644)

    def test_off_lights_the_colour_and_then_turns_it_off(self):
        self.led("white").unlink()
        os.mkfifo(self.led("white"))
        seen = []

        def reader():
            while len(seen) < 2:
                with open(self.led("white")) as f:
                    seen.extend(f.read().split())
        thread = threading.Thread(target=reader, daemon=True)
        thread.start()
        self.assertEqual(self.run_program("light", "off"), (0, ""))
        thread.join(5)
        self.assertEqual(seen, ["255", "0"])
        self.assertEqual(self.saved_word("light"), "off")

    def test_every_fan_mode_touches_only_the_fan(self):
        for mode, value in DEGREES.items():
            with self.subTest(mode):
                self.assertEqual(self.run_program("fan", mode), (0, ""))
                self.assertEqual((self.fan.read_text(), self.saved_word("fan")), (f"{value}\n", mode))
        self.assertEqual((self.hwmon / "hwmon0/temp1_crit").read_text(), "99000\n")

    def test_no_mode_aims_above_the_factory_temperature(self):
        self.assertEqual(self.run_program("fan", "quiet")[0], 2)
        self.assertLessEqual(max(DEGREES.values()), 75000)

    def test_anything_else_is_refused_and_touches_nothing(self):
        before = self.everything()
        for words in (["light"], ["light", "red"], ["light", "Blue"], ["light", ""], ["light", "blue", "white"], ["light", "../blue"],
                      ["fan"], ["fan", "90"], ["fan", "85000"], ["fan", "normal", "cool"], ["apply", "light"], ["restore", "80"], ["off"], ["--help"]):
            with self.subTest(words):
                code, text = self.run_program(*words)
                self.assertEqual((code, text.split()[0]), (2, "Usage:"))
        self.assert_untouched(before)

    def test_apply_with_nothing_or_nonsense_saved_touches_nothing(self):
        before = self.everything()
        self.assertEqual(self.run_program("apply"), (0, ""))
        self.assert_untouched(before)
        self.save("../../x", "90")
        before = self.everything()
        self.assertEqual(self.run_program("apply"), (0, ""))
        self.assert_untouched(before)

    def test_what_was_chosen_comes_back_after_a_restart(self):
        self.save("purple", "cool")
        self.assertEqual(self.run_program("apply"), (0, ""))
        self.assertEqual((self.lit(), self.fan.read_text()), (["purple"], "68000\n"))
        self.assertEqual(self.run_program("restore"), (0, ""))
        self.assertEqual((self.fan.read_text(), self.saved_word("fan"), self.saved_word("light")), ("75000\n", "cool", "purple"))

    def test_without_the_driver_of_the_light_the_fan_still_works(self):
        for colour in COLOURS:
            self.led(colour).unlink()
        self.assertEqual(self.run_program("light", "blue"), (1, "No light found: this Linux has no driver for it."))
        self.assertIsNone(self.saved_word("light"))
        self.save("blue", "max")
        self.assertEqual(self.run_program("apply")[0], 1)
        self.assertEqual(self.fan.read_text(), "60000\n")

    def test_without_the_driver_of_the_fan_the_light_still_works(self):
        write(self.hwmon / "hwmon7/name", "other\n")
        self.assertEqual(self.run_program("fan", "cool"), (1, "No fan found: this Linux has no driver for it."))
        self.assertEqual(self.run_program("restore")[0], 1)
        self.save("blue", "cool")
        self.assertEqual(self.run_program("apply")[0], 1)
        self.assertEqual((self.lit(), self.fan.read_text()), (["blue"], "75000\n"))

    @unittest.skipIf(not os.path.exists("/dev/full"), "needs /dev/full")
    def test_a_refused_write_keeps_what_was_saved(self):
        self.save("blue", "cool")
        self.replace_with(self.led("orange"), "/dev/full")
        self.assertEqual(self.run_program("light", "orange"), (1, "The console did not accept the change of light."))
        self.replace_with(self.led("white"), "/dev/full")
        self.assertEqual(self.run_program("light", "off")[0], 1)
        self.replace_with(self.fan, "/dev/full")
        self.assertEqual(self.run_program("fan", "max"), (1, "The console did not accept the change of fan."))
        self.assertEqual((self.saved_word("light"), self.saved_word("fan")), ("blue", "cool"))

    def test_a_fan_that_ignores_the_order_is_noticed(self):
        self.save(fan="cool")
        self.replace_with(self.fan, "/dev/null")
        self.assertEqual(self.run_program("fan", "max")[0], 1)
        self.assertEqual(self.saved_word("fan"), "cool")

    def test_done_but_not_saved_is_said(self):
        write(self.saved, "a file where the folder should be\n")
        self.assertEqual(self.run_program("light", "blue"), (1, "Done, but it could not be saved for the next start."))

    def test_the_state_in_words_in_both_languages(self):
        self.assertEqual(self.run_program(), (0, "Light: not chosen\nFan: not chosen (it speeds up to stay under 75 °C)"))
        self.save("off", "max")
        self.language("es_ES")
        self.assertEqual(self.run_program(), (0, "Luz: off\nVentilador: max (se acelera para no pasar de 75 °C)"))
        self.language("fr_FR")
        self.assertEqual(self.run_program()[1].split(":")[0], "Light")
        write(self.root / "etc/ps4-server/config", "PS4_LANGUAGE=es\n")
        self.assertEqual(self.run_program()[1].split(":")[0], "Luz")


@unittest.skipIf(missing("timeout"), "needs timeout, from GNU coreutils")
class RequestTest(Console):
    def setUp(self):
        super().setUp()
        self.request = self.root / "run/ps4-panel/request"
        self.request.parent.mkdir(parents=True)
        self.bin = self.temporary / "bin"
        self.asked = self.temporary / "asked"
        fake_command(self.bin, "systemctl", f'echo "$*" >>"{self.asked}"')
        self.program = prepared("server/files/usr/local/sbin/ps4-request", self.root, self.temporary)

    def ask(self, text=None):
        if text is not None:
            self.request.write_text(text + "\n")
        self.asked.unlink(missing_ok=True)
        done = subprocess.run([self.program], capture_output=True, text=True, env={"PATH": f"{self.bin}:{os.environ['PATH']}"})
        orders = self.asked.read_text().strip() if self.asked.exists() else None
        return done.returncode, orders

    def test_every_word_does_one_thing(self):
        for word, order in (("playstation", "reboot"), ("poweroff", "poweroff"), ("restart", "soft-reboot")):
            self.assertEqual(self.ask(word), (0, order))
            self.assertFalse(self.request.exists())
        for word in ("light-off", "light-blue", "light-white", "light-orange", "light-purple", "fan-normal", "fan-cool", "fan-max"):
            kind, value = word.split("-")
            self.assertEqual(self.ask(word), (0, None))
            self.assertEqual(self.saved_word(kind), value)

    def test_any_other_word_does_nothing_and_goes_away(self):
        before = self.everything()
        for word in ("", "light", "light-", "light-red", "light-apply", "fan-90", "fan-quiet", "light-blue playstation", "light-blue\nplaystation",
                     "playstation" + " " * 25 + "x", "apply", "poweroff; id", "$(id)"):
            with self.subTest(word):
                self.assertEqual(self.ask(word), (1, None))
                self.assertFalse(self.request.exists())
        self.assertEqual(self.ask(), (1, None))
        self.assert_untouched(before)

    def test_links_and_folders_are_not_orders(self):
        other = write(self.temporary / "other", "poweroff\n")
        self.request.symlink_to(other)
        self.assertEqual(self.ask(), (1, None))
        self.assertTrue(other.exists())
        (self.request / "x").mkdir(parents=True)
        self.assertEqual(self.ask(), (1, None))
        self.assertFalse(self.request.exists())

    def test_an_order_that_arrives_meanwhile_waits_for_its_turn(self):
        left = self.temporary / "left"
        fake_command(self.bin, "head", f'[ -e "{left}" ] || {{ touch "{left}"; echo playstation >"{self.request}"; }}\nexec /usr/bin/head "$@"')
        self.assertEqual(self.ask("light-blue"), (0, None))
        self.assertEqual(self.request.read_text(), "playstation\n")


if __name__ == "__main__":
    unittest.main()
