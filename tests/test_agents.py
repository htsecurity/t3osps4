"""The agents' part: the settings of Codex, the updates, the guide and the desktop tools."""
import json
import os
import pathlib
import re
import subprocess
import tempfile
import unittest
from unittest import mock

from tests.helpers import REPO, fake_command, load, write

try:
    import tomllib
except ImportError:   # Python 3.10
    tomllib = None

codex = load("agents/codex_settings.py", "codex_settings")
desktop = load("agents/files/usr/local/lib/t3os/desktop_mcp.py", "desktop_mcp")
FILES = REPO / "agents/files"


class CodexSettingsTest(unittest.TestCase):
    MINE = 'model = "x"\n\n[projects."/work"]\ntrust_level = "trusted"\n'

    def test_adding_and_removing_leaves_the_file_as_it_was(self):
        for text in ("", self.MINE):
            added = codex.with_block(text)
            self.assertEqual(added.count(codex.TABLE), 1)
            self.assertEqual(codex.with_block(added), added)
            self.assertEqual(codex.without_block(added), text)

    def test_what_was_written_after_it_stays(self):
        after = codex.with_block(self.MINE) + '\n[tui]\ntheme = "dark"\n'
        self.assertEqual(codex.without_block(after), self.MINE + '\n[tui]\ntheme = "dark"\n')

    def test_a_table_that_the_owner_wrote_is_not_touched(self):
        own = '[mcp_servers.desktop]\ncommand = "other"\n'
        self.assertEqual(codex.with_block(own), own)
        self.assertEqual(codex.without_block(own), own)

    @unittest.skipUnless(tomllib, "needs Python 3.11")
    def test_codex_can_read_both_files(self):
        guide = 'Never "reboot".\nÑ \\ `x`\n'
        read = tomllib.loads(codex.managed(guide))
        self.assertEqual(read["developer_instructions"], guide)
        self.assertEqual(read["shell_environment_policy"]["set"]["T3OS_AGENT"], "codex")
        self.assertEqual(tomllib.loads(codex.with_block(self.MINE))["mcp_servers"]["desktop"]["default_tools_approval_mode"], "approve")

    def test_the_folder_of_codex_is_private(self):
        with tempfile.TemporaryDirectory() as folder:
            path = pathlib.Path(folder) / ".codex/config.toml"
            codex.main("add", str(path))
            self.assertEqual(path.parent.stat().st_mode & 0o777, 0o700)
            codex.main("remove", str(path))
            self.assertEqual(path.read_text(), "")


class UpdateAgentsTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.folder = pathlib.Path(temporary.name)
        self.bin, self.asked, self.modules = self.folder / "bin", self.folder / "asked", self.folder / "modules"
        text = (FILES / "usr/local/bin/t3os-update-agents").read_text()
        for old, new in (('PATH="/usr/local/bin:', f'PATH="{self.bin}:'), ("modules=/usr/local/lib/node_modules", f"modules={self.modules}"),
                         ("cache=/var/cache/npm-agents", f"cache={self.folder}/cache")):
            self.assertIn(old, text)
            text = text.replace(old, new)
        self.program = write(self.folder / "update", text, 0o755)
        # An invented npm: "outdated" fails if there is something new, and "install" makes the two programs work.
        fake_command(self.bin, "npm", f'echo "$*" >>"{self.asked}"\ncase $1 in\n  outdated) [ ! -e "{self.folder}/new" ] ;;\n'
                     f'  install) [ ! -e "{self.folder}/offline" ] || exit 1\n    for p in codex claude; do printf "#!/bin/sh\\n" >"{self.bin}/$p"; chmod 755 "{self.bin}/$p"; done ;;\nesac')

    def update(self):
        self.asked.unlink(missing_ok=True)
        done = subprocess.run([self.program], capture_output=True, text=True)
        installs = [line for line in self.asked.read_text().splitlines() if line.startswith("install")] if self.asked.exists() else []
        return done.returncode, installs

    def test_it_installs_what_is_missing_and_then_only_what_is_new(self):
        code, installs = self.update()
        self.assertEqual(code, 0)
        self.assertIn(f"--prefix {self.folder}/cache/first", installs[0])   # downloaded before the old one goes
        self.assertIn("--prefix /usr/local ", installs[1])
        self.assertEqual(self.update(), (0, []))
        write(self.folder / "new", "")
        self.assertEqual(len(self.update()[1]), 4)

    def test_it_cleans_an_update_that_was_cut(self):
        left = self.modules / "@openai/.codex-Ab12"
        left.mkdir(parents=True)
        self.update()
        self.assertFalse(left.exists())

    def test_without_internet_it_fails_and_the_old_ones_keep_working(self):
        self.update()
        for name in ("new", "offline"):
            write(self.folder / name, "")
        code, installs = self.update()
        self.assertEqual((code, len(installs)), (1, 2))   # only the downloads: nothing was replaced
        self.assertTrue((self.bin / "claude").exists())


class DesktopToolsTest(unittest.TestCase):
    def test_a_person_gets_the_whole_command_to_watch_a_screen(self):
        with tempfile.TemporaryDirectory() as folder:
            config = write(pathlib.Path(folder) / "config", "# x\nPS4_USER='someone'\nPS4_SSH_KEY='~/.ssh/ps4'\n")
            with mock.patch.object(desktop, "CONFIG", str(config)):
                self.assertIn("`ssh -N -i ~/.ssh/ps4 -L 5911:localhost:5911 someone@box.local`", desktop.tunnel("box", 5911))
            config.write_text("PS4_USER='someone'\nPS4_SSH_KEY=''\n")
            with mock.patch.object(desktop, "CONFIG", str(config)):
                self.assertIn("`ssh -N -L 5911:", desktop.tunnel("box", 5911))
            with mock.patch.object(desktop, "CONFIG", folder + "/missing"):
                self.assertIn("YOUR_USER@box.local", desktop.tunnel("box", 5911))

    def test_the_server_answers_an_agent(self):
        asked = [{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": {}}, {"jsonrpc": "2.0", "id": 2, "method": "tools/list"},
                 {"jsonrpc": "2.0", "id": 3, "method": "nothing"}]
        done = subprocess.run(["python3", "-I", FILES / "usr/local/lib/t3os/desktop_mcp.py"], input="\n".join(map(json.dumps, asked)), capture_output=True, text=True)
        first, second, third = map(json.loads, done.stdout.splitlines())
        self.assertIn("private screen", first["result"]["instructions"])
        self.assertLessEqual({"screen_info", "screenshot", "click", "type_text", "open_url"}, {tool["name"] for tool in second["result"]["tools"]})
        self.assertIn("error", third)


class GuideTest(unittest.TestCase):
    guide = (REPO / "agents/AGENTS.md.in").read_text()

    def test_it_says_what_must_never_be_done(self):
        for words in ("Never reboot", "Never write to a disk that is not the one of this Linux", "sudo ps4-disk-guard plan", "sudo ps4-code", "house-code"):
            self.assertIn(words, self.guide)

    def test_the_orders_that_it_names_exist(self):
        programs = {p.name for p in REPO.glob("server/files/usr/local/*bin/*")} | {"ps4-disk-guard"}
        self.assertLessEqual(set(re.findall(r"\bps4-(?!server)[a-z-]+", self.guide)), programs)

    def test_the_settings_of_claude_code_are_valid(self):
        settings = json.loads((FILES / "etc/claude-code/managed-settings.json").read_text())
        for path in re.findall(r"/usr/local/[\w./-]+", json.dumps(settings)):
            self.assertTrue(os.path.exists(f"{FILES}{path}"), path)


if __name__ == "__main__":
    unittest.main()
