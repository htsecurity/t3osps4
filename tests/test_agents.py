"""The agents' part: the settings of Codex, the updates, the guide and the desktop tools."""
import json
import os
import pathlib
import re
import subprocess
import tempfile
import unittest
from unittest import mock

from tests.helpers import REPO, fake_command, load, mode_of, write

try:
    import tomllib
except ImportError:   # Python 3.10
    tomllib = None

codex = load("agents/codex_settings.py", "codex_settings")
desktop = load("agents/files/usr/local/lib/t3os/desktop_mcp.py", "desktop_mcp")
space = load("agents/files/usr/local/bin/t3os-space", "t3os_space")
FILES = REPO / "agents/files"
LOOKING = {"screen_info", "screenshot", "windows", "wait"}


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

    @unittest.skipUnless(tomllib, "needs Python 3.11")
    def test_codex_only_looks_without_asking(self):
        server = tomllib.loads(codex.with_block(self.MINE))["mcp_servers"]["desktop"]
        self.assertEqual(set(server), {"command", "args", "tools"})   # nothing that covers every tool
        self.assertEqual(server["tools"], {name: {"approval_mode": "approve"} for name in LOOKING})
        self.assertLessEqual(LOOKING, set(desktop.TOOLS))

    def test_a_version_that_let_everything_through_is_replaced(self):
        old = f'{codex.START}\n{codex.TABLE}\ncommand = "x"\ndefault_tools_approval_mode = "approve"\n{codex.END}\n'
        after = '\n[tui]\ntheme = "dark"\n'
        new = codex.with_block(f"{self.MINE}\n{old}{after}")
        self.assertNotIn("default_tools_approval_mode", new)
        self.assertEqual(new.count(codex.TABLE), 1)
        self.assertIn(codex.BLOCK, new)
        self.assertEqual(codex.without_block(new), self.MINE + after)

    @unittest.skipUnless(tomllib, "needs Python 3.11")
    def test_what_codex_remembers_of_the_tools_goes_with_them(self):
        always = '\n[mcp_servers.desktop.tools.launch]\napproval_mode = "approve"\n'
        other = '\n[mcp_servers.other.tools.launch]\napproval_mode = "approve"\n'
        left = tomllib.loads(codex.without_block(codex.with_block(self.MINE) + always + other))
        self.assertEqual(left["mcp_servers"], {"other": {"tools": {"launch": {"approval_mode": "approve"}}}})
        self.assertEqual(left["projects"], {"/work": {"trust_level": "trusted"}})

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
                     f'  install) [ ! -e "{self.folder}/offline" ] || exit 1\n    for p in codex claude; do printf "#!/bin/sh\\nmkdir -p \\"\\$HOME/.mine\\"\\n" >"{self.bin}/$p"; chmod 755 "{self.bin}/$p"; done ;;\nesac')

    def update(self):
        self.asked.unlink(missing_ok=True)
        home = self.folder / "home"
        home.mkdir(exist_ok=True)
        done = subprocess.run([self.program], capture_output=True, text=True, env={**os.environ, "HOME": str(home)})
        self.assertEqual(list(home.iterdir()), [])   # the two programs make a folder in it as soon as they start
        self.assertFalse((self.folder / "cache").exists())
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


    def test_its_programs_get_the_key_of_the_screen(self):
        with tempfile.TemporaryDirectory(prefix="with space ") as home, mock.patch.dict(os.environ, {"HOME": home, "XAUTHORITY": "/another"}):
            self.assertEqual(desktop.prefix(":103"), "DISPLAY=:103")
            key = write(f"{home}/.cache/t3os/spaces/3/Xauthority", "x")
            self.assertEqual(desktop.prefix(":103"), f"DISPLAY=:103 XAUTHORITY='{key}'")
            self.assertEqual(desktop.on_screen(":103")["XAUTHORITY"], str(key))
            main = write(f"{home}/.config/t3os/main.xauth", "x")
            self.assertEqual(desktop.on_screen(":99")["XAUTHORITY"], str(main))
            self.assertEqual(desktop.on_screen("localhost:10.0")["XAUTHORITY"], "/another")   # not one of ours

    def test_tailscale_is_not_asked_unless_the_screens_are_shared(self):
        answer = json.dumps({"TCP": {"5911": {"TCPForward": "localhost:5911"}}})
        with tempfile.TemporaryDirectory() as folder, mock.patch.object(desktop.subprocess, "check_output", return_value=answer) as asked:
            for text, shared in (("", False), ("PS4_SHARE_SCREENS='no'\n", False), ("PS4_SHARE_SCREENS='yes'\n", True)):
                config = write(pathlib.Path(folder) / "config", text)
                with mock.patch.object(desktop, "CONFIG", str(config)):
                    self.assertEqual(desktop.shared_on_tailnet(5911), shared)
                    self.assertEqual(asked.called, shared)


class ScreensTest(unittest.TestCase):
    """t3os-space with an invented systemd and an invented Tailscale."""
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.home = pathlib.Path(temporary.name)
        self.config = write(self.home / "config", "PS4_USER='someone'\nPS4_SHARE_SCREENS='no'\n")
        self.marker = self.home / ".config/t3os/shared-on-tailnet"
        self.started, self.asked, self.ports = [], [], {}
        for name, new in (("HOME", str(self.home)), ("CONFIG", str(self.config)), ("SHARED_ONCE", str(self.marker)), ("BY_KEY", str(self.home / "by-key")),
                          ("tailscale_serve", self.tailscale), ("keep_awake", lambda *a: None), ("sweep", lambda *a: None), ("taken", lambda n: False),
                          ("listens", lambda n: True), ("x_socket", lambda n: str(self.home / f"X{n}"))):
            patch = mock.patch.object(space, name, new)
            patch.start()
            self.addCleanup(patch.stop)
        patch = mock.patch.object(space.subprocess, "run", self.systemd)
        patch.start()
        self.addCleanup(patch.stop)
        self.spaces = space.Spaces()

    def systemd(self, argv, **_):
        self.started.append(argv)
        if "Xvnc" in argv:
            write(space.x_socket(1), "")

    def tailscale(self, *words):
        self.asked.append(words)
        if words[0] == "status":
            return json.dumps({"TCP": self.ports} if self.ports else {})
        if words[-1] == "off":
            del self.ports[words[0].partition("=")[2]]
        else:
            self.ports[words[2]] = {"TCPForward": words[3].removeprefix("tcp://")}
        return ""

    def share_screens(self, answer):
        self.config.write_text(f"PS4_SHARE_SCREENS='{answer}'\n")

    def test_every_screen_has_a_key_of_its_own_that_only_the_user_can_read(self):
        path = pathlib.Path(space.xauthority(1))
        space.make_key(str(path))
        first = path.read_bytes()
        self.assertEqual((mode_of(path), mode_of(path.parent)), (0o600, 0o700))
        name = b"MIT-MAGIC-COOKIE-1"
        head = b"\xff\xff" + b"\0\0" + b"\0\0" + b"\0\x12" + name + b"\0\x10"   # any address, any number, and 16 bytes
        self.assertEqual((first[:-16], len(first)), (head, len(head) + 16))
        path.chmod(0o644)
        space.make_key(str(path))
        self.assertNotEqual(path.read_bytes(), first)
        self.assertEqual(mode_of(path), 0o600)
        self.assertEqual([p.name for p in path.parent.iterdir()], ["Xauthority"])

    def test_the_server_asks_for_the_key_and_the_programs_have_it(self):
        n = self.spaces.create("a test")
        key = space.xauthority(n)
        self.assertTrue(os.path.exists(key))
        server = next(argv for argv in self.started if "Xvnc" in argv)
        self.assertEqual(server[server.index("-auth") + 1], key)
        self.assertEqual((n, len(self.started)), (1, 3))   # the server, the windows and the bar
        for argv in self.started:
            self.assertIn(f"XAUTHORITY={key}", argv[:argv.index("--")])
        self.spaces.destroy(n)
        self.assertFalse(os.path.exists(key))

    def test_tailscale_is_not_called_unless_the_owner_wants_it(self):
        self.spaces.destroy(self.spaces.create("a test"))
        self.config.unlink()
        self.spaces.share()
        self.assertEqual((self.asked, self.marker.exists()), ([], False))

    def test_the_screens_are_shared_and_taken_out_again(self):
        self.share_screens("yes")
        n = self.spaces.create("a test")
        self.assertEqual(self.ports, {str(space.port(n)): {"TCPForward": f"localhost:{space.port(n)}"}})
        self.ports["443"] = {"TCPForward": "localhost:3000"}   # something of the user
        self.share_screens("no")
        self.spaces.share()
        self.assertEqual((list(self.ports), self.marker.exists()), (["443"], False))
        self.asked.clear()
        self.spaces.share()
        self.assertEqual(self.asked, [])

    def test_removing_the_part_takes_the_screens_out(self):
        self.share_screens("yes")
        self.spaces.create("a test")
        with mock.patch.object(space, "SPACES", space.Spaces()), mock.patch.object(space.sys, "argv", ["t3os-space", "unshare"]), \
                mock.patch.object(space, "listens", lambda n: False):   # they have been stopped
            space.main()
        self.assertEqual((self.ports, self.marker.exists()), ({}, False))

    def test_the_main_screen_has_a_key_too(self):
        units = {name: (FILES / f"etc/systemd/user/t3os-{name}.service").read_text() for name in ("display", "wm", "panel")}
        self.assertIn("ExecStartPre=/usr/bin/python3 /usr/local/bin/t3os-space key %h/.config/t3os/main.xauth\n", units["display"])
        self.assertIn("Xvnc :99 -auth %h/.config/t3os/main.xauth ", units["display"])
        for name in ("wm", "panel"):
            self.assertIn("Environment=DISPLAY=:99 XAUTHORITY=%h/.config/t3os/main.xauth\n", units[name])


class AgentShellTest(unittest.TestCase):
    """agent-shell.sh, in the shell of an agent without a screen of its own yet."""
    def shell(self, home, **environment):
        done = subprocess.run(["bash", "-c", f". '{FILES}/usr/local/lib/t3os/agent-shell.sh'; echo \"${{DISPLAY-none}} ${{XAUTHORITY-none}}\""],
                              capture_output=True, text=True, env={"PATH": os.environ["PATH"], "HOME": home, "T3OS_AGENT": "claude",
                                                                   "CLAUDE_CODE_SESSION_ID": "no-such-session", **environment})
        self.assertEqual(done.stderr, "")
        return done.stdout.strip()

    def test_the_key_goes_with_the_screen(self):
        with tempfile.TemporaryDirectory() as home:
            main = write(f"{home}/.config/t3os/main.xauth", "x")
            self.assertEqual(self.shell(home, T3OS_DISPLAY=":99"), f":99 {main}")
            self.assertEqual(self.shell(home, DISPLAY=":99", XAUTHORITY=str(main)), "none none")
            self.assertEqual(self.shell(home, DISPLAY=":103", T3OS_SCREEN="another :103", XAUTHORITY=f"{home}/.cache/t3os/spaces/3/Xauthority"), "none none")
            self.assertEqual(self.shell(home, DISPLAY="localhost:10.0", XAUTHORITY=f"{home}/.Xauthority"), f"localhost:10.0 {home}/.Xauthority")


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
        self.assertEqual(set(settings), {"env", "hooks"})   # no permissions: Claude Code asks as it always does
        for path in re.findall(r"/usr/local/[\w./-]+", json.dumps(settings)):
            self.assertTrue(os.path.exists(f"{FILES}{path}"), path)


if __name__ == "__main__":
    unittest.main()
