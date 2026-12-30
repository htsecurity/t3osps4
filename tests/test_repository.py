"""What must be true of every file of the repository."""
import json
import re
import subprocess
import unittest

from tests.helpers import REPO

LONGEST = 800   # lines
BINARY = (".ttf", ".jpg", ".png", ".webp")
TESTS = "tests/"


def files():
    listed = subprocess.run(["git", "ls-files", "--cached", "--others", "--exclude-standard"], cwd=REPO, capture_output=True, text=True, check=True).stdout
    return [name for name in listed.splitlines() if (REPO / name).is_file()]


class RepositoryTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.texts = {name: (REPO / name).read_text(encoding="utf-8") for name in files() if not name.endswith(BINARY)}

    def matches(self, pattern, flags=0, skip=()):
        return [(name, m[0]) for name, text in self.texts.items() if name not in skip for m in re.finditer(pattern, text, flags)]

    def test_there_is_nothing_of_a_particular_person(self):
        # 192.0.2.x is reserved for examples. The rest are ranges, not addresses of a home.
        allowed = r"127\.0\.0\.1|0\.0\.0\.0|192\.0\.2\.\d+|172\.16\.0\.0"
        found = [m for m in self.matches(r"(?<![\d.])\d{1,3}(?:\.\d{1,3}){3}(?![\d.])") if not re.fullmatch(allowed, m[1])]
        self.assertEqual(found, [])
        self.assertEqual(self.matches(r"/(?:Users|home)/(?!ps4\b|\$|you\b)[a-z][\w-]+"), [])
        self.assertEqual(self.matches(r"\b(?:[0-9a-f]{2}:){5}[0-9a-f]{2}\b", re.I), [])
        # The first ones are not e-mail addresses: services of systemd, and how to sign in with SSH.
        allowed = r"(getty@tty1|user@UID|systemd-zram-setup@zram0)\.service(\.d)?|(someone|YOUR_USER)@box\.local|noreply@[\w.-]+"
        self.assertEqual([m for m in self.matches(r"[\w.+-]+@[\w-]+\.\w[\w.-]*\w") if not re.fullmatch(allowed, m[1])], [])
        # The keys of a console have their own folder, and nothing here needs its name.
        self.assertEqual(self.matches(r"(?<![\w.])keys/[\w.-]+", skip=(".gitignore",)), [])
        self.assertEqual(self.matches(r"-----BEGIN [A-Z ]*PRIVATE KEY|ssh-(?:rsa|ed25519) AAAA"), [])

    def test_nothing_is_left_half_done(self):
        self.assertEqual(self.matches(r"\b(?:TODO|FIXME|XXX|HACK|MISSING|FALTA)\b", skip=("tests/test_repository.py",)), [])

    def test_no_file_is_too_long(self):
        self.assertEqual([name for name, text in self.texts.items() if text.count("\n") >= LONGEST], [])

    def test_both_languages_say_the_same_things(self):
        texts = {language: json.loads(self.texts[f"server/panel/web/text/{language}.json"]) for language in ("en", "es")}

        def shape(value):
            return {k: shape(v) for k, v in value.items()} if isinstance(value, dict) else sorted(re.findall(r"\{\w+\}|%\w", value))
        self.assertEqual(shape(texts["en"]), shape(texts["es"]))

    def test_every_sentence_of_the_shell_programs_has_two_languages(self):
        for name, text in self.texts.items():
            if not name.startswith("server/files/usr/local/"):
                continue
            joined = text.replace("\\\n", " ")
            for call in re.finditer(r'(?<![\w"-])(?:say|fail) ("(?:[^"\\]|\\.)*")(\s+"(?:[^"\\]|\\.)*")?', joined):
                self.assertTrue(call[2] or "$1" in call[1], f"{name}: {call[0]}")

    def test_programs_can_be_run_and_the_rest_cannot(self):
        for name, text in self.texts.items():
            program = text.startswith("#!")
            self.assertEqual(bool((REPO / name).stat().st_mode & 0o111), program, name)


if __name__ == "__main__":
    unittest.main()
