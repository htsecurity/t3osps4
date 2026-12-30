"""install.sh, in a test folder: which files it puts, and that it takes away exactly those."""
import os
import pathlib
import re
import shutil
import subprocess
import tempfile
import unittest
from unittest import mock

from tests.helpers import REPO, fake_command, missing, mode_of, write

PARTS = ("guard", "panel", "agents", "tuning")


class InstallTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.temporary = pathlib.Path(temporary.name)
        self.root = self.temporary / "root"
        self.root.mkdir()
        self.bin = self.temporary / "bin"
        # Building the panel for real is one test of its own: here Go only says that it is new enough.
        fake_command(self.bin, "go", 'case "$*" in "env GOVERSION") echo go1.99.0 ;;\n'
                     '*) while [ "$1" != -o ]; do shift; done; echo "a panel" >"$2" ;; esac')
        if missing("sha256sum"):
            fake_command(self.bin, "sha256sum", 'exec shasum -a 256 "$@"')
        self.config = write(self.temporary / "config", "")

    def install(self, *words, force=True, root=True, config=True, answer="yes\n"):
        extra = [*(["--config", str(self.config)] if config else []), *(["--force-test"] if force else []), *(["--root", str(self.root)] if root else [])]
        environment = {**os.environ, "PATH": f"{self.bin}:{os.environ['PATH']}"}
        done = subprocess.run([REPO / "install.sh", *extra, *words], input=answer, capture_output=True, text=True, env=environment)
        return done.returncode, done.stdout, done.stderr

    def good(self, *words, **options):
        code, out, error = self.install(*words, **options)
        self.assertEqual((code, error), (0, ""), out)
        return out

    def tree(self):
        return {f"/{p.relative_to(self.root)}": p.read_bytes() for p in self.root.rglob("*") if p.is_file()}

    def folders(self):
        return {f"/{p.relative_to(self.root)}" for p in self.root.rglob("*") if p.is_dir()}

    def planned(self, out):
        return set(re.findall(r"^     [+~=] (\S+) ", out, re.M))

    # The plan

    def test_the_plan_changes_nothing_and_needs_no_permission(self):
        out = self.good("plan", force=False, root=False)
        for part in PARTS:
            self.assertIn(f"\n== {part}: ", out)
        self.assertTrue(out.endswith("Nothing has been changed.\n"))
        self.assertEqual(self.tree(), {})

    def test_the_plan_names_every_file_that_the_installation_puts(self):
        there = {"/etc/ps4-server/config"}
        for part in PARTS:
            with self.subTest(part):
                planned = self.planned(self.good("plan", part))
                self.good("install", part)
                now = {path for path in self.tree() if not path.startswith("/var/lib/ps4-server/")}
                self.assertEqual(now - there, planned)
                there |= now

    def test_the_plan_says_which_files_are_there_already(self):
        write(self.root / "etc/samba/smb.conf", "mine\n")
        self.assertRegex(self.good("plan", "panel"), r"~ /etc/samba/smb.conf ")
        self.good("install", "panel")
        self.assertRegex(self.good("plan", "panel"), r"= /etc/samba/smb.conf ")

    def test_the_panel_is_for_the_processor_of_this_computer(self):
        fake_command(self.bin, "go", 'case "$*" in "env GOVERSION") echo go1.99.0 ;;\n'
                     '*) while [ "$1" != -o ]; do shift; done; echo "$GOOS $GOARCH $GOAMD64" >"$2" ;; esac')
        for kernel, machine, wanted in (("Linux", "x86_64", "amd64"), ("Linux", "aarch64", "arm64"), ("Darwin", "arm64", "amd64")):
            with self.subTest(machine):
                fake_command(self.bin, "uname", f'case $1 in -s) echo {kernel} ;; *) echo {machine} ;; esac')
                self.good("install", "panel")
                self.assertEqual((self.root / "usr/local/bin/ps4-panel").read_text(), f"linux {wanted} v1\n")

    # Where it refuses

    @unittest.skipIf(os.geteuid() == 0, "it would have the right to go on")
    def test_it_refuses_a_computer_that_is_not_a_ps4(self):
        for words in (["install", "guard"], ["install", "panel", "agents"]):
            code, _, error = self.install(*words, force=False, root=False)
            self.assertEqual(code, 1)
            self.assertRegex(error, "Nothing has been changed|this needs sudo|there is no user called")

    def test_the_test_folder_needs_force_test(self):
        code, _, error = self.install("install", "guard", force=False)
        self.assertEqual(code, 1)
        self.assertIn("needs --force-test", error)
        self.assertEqual(self.tree(), {})

    def test_wrong_words_show_how_to_use_it(self):
        for words in ([], ["install"], ["remove"], ["install", "everything"], ["guard"], ["plan", "install", "guard"], ["--config"], ["--help"]):
            with self.subTest(words):
                code, out, error = self.install(*words)
                self.assertEqual((code, out), (2, ""))
                self.assertIn("./install.sh plan [PART...]", error)

    def test_it_recognises_a_ps4_with_ubuntu(self):
        script = (REPO / "install.sh").read_text()
        body = script[script.index("why_not_here() {"):script.index("missing_packages() {")]
        fake_command(self.bin, "uname", '[ "$1" = -s ] && echo Linux || echo x86_64')
        write(self.root / "etc/os-release", 'ID=ubuntu\nVERSION_ID="26.04"\n')

        def reason():
            return subprocess.run(["bash", "-c", f"set -euo pipefail; ROOT='{self.root}'\n{body}\nwhy_not_here"], capture_output=True, text=True,
                                  check=True, env={"PATH": f"{self.bin}:{os.environ['PATH']}"}).stdout.strip()
        self.assertEqual(reason(), "systemd is not running")
        (self.root / "run/systemd/system").mkdir(parents=True)
        write(self.root / "sys/bus/pci/devices/0/vendor", "0x8086\n")
        write(self.root / "sys/bus/pci/devices/0/device", "0x9085\n")
        self.assertEqual(reason(), "this computer does not look like a PS4")
        write(self.root / "sys/bus/pci/devices/1/vendor", "0x104d\n")
        write(self.root / "sys/bus/pci/devices/1/device", "0x90a4\n")
        self.assertEqual(reason(), "")
        shutil.rmtree(self.root / "sys/bus")
        (self.root / "sys/class/leds/ps4:white:status").mkdir(parents=True)
        self.assertEqual(reason(), "")
        write(self.root / "etc/os-release", 'ID=ubuntu\nVERSION_ID="24.04"\n')
        self.assertEqual(reason(), "this is not Ubuntu 26.04")

    # The settings

    def test_settings_reach_the_files(self):
        self.config.write_text("PS4_USER=someone\nPS4_SHARE_DIR=/mnt/films\nPS4_TV_AUTOLOGIN=yes\nPS4_KEYBOARD=gb\nPS4_TIMEZONE=Europe/London\n"
                               "PS4_WRITABLE_DISKS=/dev/disk/by-id/usb-A_1 /dev/disk/by-id/usb-B-0:0\nPS4_PROJECTS_DIR=/work\n")
        write(self.root / "etc/default/keyboard", 'XKBMODEL="pc105"\nXKBLAYOUT="us"\nXKBVARIANT="intl"\n')
        out = self.good("install", "panel", "agents")
        files = self.tree()
        self.assertIn(b"path = /mnt/films\n", files["/etc/samba/smb.conf"])
        self.assertIn(b"valid users = someone\n", files["/etc/samba/smb.conf"])
        self.assertIn(b"-share-user someone\n", files["/etc/systemd/system/ps4-panel.service"])
        self.assertIn(b"--autologin someone ", files["/etc/systemd/system/getty@tty1.service.d/ps4-autologin.conf"])
        self.assertEqual(files["/etc/default/keyboard"], b'XKBMODEL="pc105"\nXKBLAYOUT="gb"\nXKBVARIANT=""\n')
        self.assertTrue(files["/etc/ps4-server/writable-disks"].endswith(b"\n/dev/disk/by-id/usb-A_1\n/dev/disk/by-id/usb-B-0:0\n"))
        self.assertIn(b"Projects go in `/work`", files["/etc/t3os/AGENTS.md"])
        self.assertEqual(files["/etc/t3os/AGENTS.md"], files["/etc/claude-code/CLAUDE.md"])
        self.assertIn(b"PS4_USER='someone'\n", files["/etc/ps4-server/config"])
        self.assertIn(b"PS4_SHARE_SCREENS='no'\n", files["/etc/ps4-server/config"])
        self.assertIn("not run: timedatectl set-timezone Europe/London", out)
        for path, text in files.items():
            if not path.endswith(".ttf"):
                self.assertIsNone(re.search(rb"@[A-Z_]+@", text), path)

    def test_the_settings_of_the_last_time_are_used_again(self):
        self.config.write_text("PS4_USER=someone\nPS4_WRITABLE_DISKS=/dev/disk/by-id/a /dev/disk/by-id/b\n")
        self.good("install", "guard")
        if (REPO / "config").exists():
            self.skipTest("this clone has a config of its own")
        out = self.good("plan", "guard", config=False)
        self.assertIn(f"from {self.root}/etc/ps4-server/config, for the user someone", out)

    def test_without_choices_nothing_personal_is_changed(self):
        self.good("install", "panel")
        self.assertNotIn("/etc/default/keyboard", self.tree())
        self.assertNotIn("/etc/systemd/system/getty@tty1.service.d/ps4-autologin.conf", self.tree())

    def test_the_panel_reaches_the_graphics_only_where_there_is_a_group_for_it(self):
        addition = "/etc/systemd/system/ps4-panel.service.d/graphics.conf"
        write(self.root / "etc/group", "root:x:0:\nprerender:x:9:\n")
        out = self.good("plan", "panel")
        self.assertNotIn(addition, self.planned(out))
        self.assertIn("the statistics page will not show the graphics", out)
        self.good("install", "panel")
        self.assertNotIn(addition, self.tree())
        write(self.root / "etc/group", "root:x:0:\nrender:x:992:\n")
        out = self.good("plan", "panel")
        self.assertIn(addition, self.planned(out))
        self.assertIn("The panel may read the graphics chip (group render)", out)
        self.good("install", "panel")
        self.assertIn(b"\nSupplementaryGroups=render\n", self.tree()[addition])
        self.good("remove", "panel")
        self.assertEqual(set(self.tree()), {"/etc/group"})

    def test_values_that_could_do_harm_are_refused(self):
        for line in ("PS4_USER=root; id", "PS4_USER=", "PS4_USER=Upper", "PS4_SHARE_DIR=relative", "PS4_SHARE_DIR=/srv/a b", "PS4_SHARE_DIR=/srv/../etc",
                     "PS4_SHARE_DIR=/srv/$(id)", "PS4_SSH_KEY=~/.ssh/key'; id'", "PS4_LANGUAGE=fr", "PS4_TIMEZONE=../../etc/passwd", "PS4_KEYBOARD=es\"",
                     "PS4_TV_AUTOLOGIN=maybe", "PS4_WRITABLE_DISKS=/dev/sda", "PS4_WRITABLE_DISKS=/dev/disk/by-id/../sda", "PATH=/tmp", "echo hello"):
            with self.subTest(line):
                self.config.write_text(f"# a comment\n\n{line}\n")
                code, _, error = self.install("install", "panel", "guard")
                self.assertEqual(code, 1)
                self.assertIn("line 3: ", error)
                self.assertEqual(self.tree(), {})

    def test_root_is_never_the_user(self):
        self.config.write_text("PS4_USER=root\n")
        self.assertIn("cannot be root", self.install("install", "panel")[2])

    # Putting and taking away

    def test_everything_goes_away_and_what_was_there_comes_back(self):
        before = {"etc/samba/smb.conf": "[global]\n", "etc/claude-code/managed-settings.json": "{}\n", "etc/avahi/other": "x\n"}
        for path, text in before.items():
            write(self.root / path, text, 0o600)
        tree, folders = self.tree(), self.folders()
        self.good("install", *PARTS)
        self.assertNotEqual(self.tree()["/etc/samba/smb.conf"], b"[global]\n")
        self.good("remove", *PARTS)
        self.assertEqual(self.tree(), tree)
        self.assertEqual(self.folders() - folders, {"/var", "/var/lib"})
        self.assertEqual(mode_of(self.root / "etc/samba/smb.conf"), 0o600)

    def test_it_can_be_repeated(self):
        self.good("install", *PARTS)
        first = self.tree()
        self.good("install", *PARTS)
        self.assertEqual({p: sorted(t.splitlines()) for p, t in self.tree().items()}, {p: sorted(t.splitlines()) for p, t in first.items()})

    def test_the_modes_of_the_files(self):
        self.good("install", *PARTS)
        for path in ("usr/local/sbin/ps4-disk-guard", "usr/local/bin/ps4-panel", "usr/local/sbin/ps4-code", "usr/local/sbin/ps4-fan-guard", "usr/local/bin/t3os-space", "usr/local/lib/t3os/panel"):
            self.assertEqual(mode_of(self.root / path), 0o755, path)
        for path in ("etc/systemd/system/ps4-panel.service", "usr/local/lib/ps4-server/common.sh", "etc/samba/smb.conf", "etc/ps4-server/config"):
            self.assertEqual(mode_of(self.root / path), 0o644, path)

    def test_a_file_that_the_owner_edited_is_kept_aside(self):
        self.good("install", "panel")
        smb = self.root / "etc/samba/smb.conf"
        smb.write_text(smb.read_text() + "# my line\n")
        self.assertIn("/etc/samba/smb.conf had been edited", self.good("install", "panel"))
        self.assertNotIn("my line", smb.read_text())
        kept = self.root / "var/lib/ps4-server/changed/etc/samba/smb.conf"
        self.assertIn("my line", kept.read_text())
        smb.write_text("another\n")
        self.good("remove", "panel")
        self.assertFalse(smb.exists())
        self.assertEqual(kept.read_text(), "another\n")

    def test_a_file_that_a_new_version_does_not_have_goes_away(self):
        self.config.write_text("PS4_TV_AUTOLOGIN=yes\n")
        self.good("install", "panel")
        self.config.write_text("PS4_TV_AUTOLOGIN=no\n")
        self.good("install", "panel")
        self.assertFalse((self.root / "etc/systemd/system/getty@tty1.service.d/ps4-autologin.conf").exists())

    def test_a_cut_before_the_file_changed_does_not_lose_the_original(self):
        smb = write(self.root / "etc/samba/smb.conf", "[global]\n")
        self.good("install", "panel")
        smb.write_text("[global]\n")   # as if the power had gone right before the last step
        self.good("install", "panel")
        self.good("remove", "panel")
        self.assertEqual(smb.read_text(), "[global]\n")

    def test_what_it_keeps_and_what_it_forgets_on_removal(self):
        self.good("install", "panel")
        write(self.root / "var/lib/ps4-server/house-code", "fake-0001-0001\n")
        film = write(self.root / "srv/shared/Movies/film", "x")
        self.good("remove", "panel")
        self.assertTrue(film.exists())
        self.assertFalse((self.root / "var/lib/ps4-server").exists())
        self.assertFalse((self.root / "etc/ps4-server").exists())

    def test_the_services_of_others_stay_as_they_were(self):
        for before, order in (("enabled", "restart avahi-daemon.service"), ("disabled", "disable -q --now avahi-daemon.service avahi-daemon.socket")):
            with self.subTest(before):
                self.good("install", "panel")
                write(self.root / "var/lib/ps4-server/before/avahi", f"{before}\n")
                self.assertIn(f"not run: systemctl {order}\n", self.good("remove", "panel"))

    def test_the_time_zone_and_the_keyboard_go_back_although_the_settings_changed_meanwhile(self):
        """Seen on a virtual machine: with a later config that did not name them, both stayed changed."""
        apply = "not run: setupcon -k --save-only"
        write(self.root / "etc/default/keyboard", 'XKBLAYOUT="us"\n')
        self.config.write_text("PS4_TIMEZONE=Europe/London\nPS4_KEYBOARD=gb\n")
        self.assertIn(apply, self.good("install", "panel"))
        self.assertNotIn(apply, self.good("install", "panel"))   # nothing new
        write(self.root / "var/lib/ps4-server/before/timezone", "Etc/UTC\n")
        self.config.write_text("PS4_TIMEZONE=\nPS4_KEYBOARD=\n")
        for kept in (self.root / "var/lib/ps4-server/originals").rglob("keyboard"):
            os.utime(kept, (1, 1))
        self.assertIn(apply, self.good("install", "panel"))
        # setupcon keeps the old map if the settings are older than it.
        self.assertGreater((self.root / "etc/default/keyboard").stat().st_mtime, 1_000_000)
        self.assertEqual((self.root / "etc/default/keyboard").read_text(), 'XKBLAYOUT="us"\n')
        self.assertIn("not run: timedatectl set-timezone Etc/UTC", self.good("remove", "panel"))
        self.assertNotIn("set-timezone", self.good("install", "panel") + self.good("remove", "panel"))

    def test_the_running_kernel_goes_back_too(self):
        """Seen on a virtual machine: without the file, Ubuntu's protection stayed off until the next start."""
        before = {"kernel/apparmor_restrict_unprivileged_userns": "1", "fs/inotify/max_user_instances": "128", "kernel/printk": "4\t4\t1\t7"}
        values = {self.root / "proc/sys" / path: value for path, value in before.items()}
        for path, value in values.items():
            write(path, value + "\n")
        self.good("install", "panel", "agents")
        for path in values:   # what sysctl does
            path.write_text("0\n")
        self.good("install", "panel", "agents")   # a repetition does not note the new ones
        self.good("remove", "panel", "agents")
        self.assertEqual({path: path.read_text().strip() for path in values}, values)

    def test_packages_that_a_cut_left_half_installed_are_finished_first(self):
        """Seen on a virtual machine: without this, apt refuses everything."""
        order = "not run: dpkg --configure -a"
        self.assertNotIn(order, self.good("install", "panel"))
        write(self.root / "var/lib/dpkg/updates/0001", "")
        out = self.good("install", "panel")
        self.assertLess(out.index(order), out.index("not run: apt-get update"))

    def test_nothing_is_left_of_a_file_that_did_not_fit(self):
        """Seen on a virtual machine with a full disk, and what a power cut would leave."""
        fake_command(self.bin, "install", 'for last; do :; done; case $last in *smb.conf.new) echo half >"$last"; exit 1 ;; esac; exec /usr/bin/install "$@"')
        self.assertEqual(self.install("install", "panel")[0], 1)
        self.assertEqual([p for p in self.root.rglob("*.new")], [])
        (self.bin / "install").unlink()
        write(self.root / "etc/samba/smb.conf.new", "half")
        write(self.root / "var/lib/ps4-server/installed/panel.new", "half")
        self.good("remove", "panel")
        self.assertEqual(self.tree(), {})

    def test_go_writes_nothing_in_the_home_of_who_installs(self):
        home = self.temporary / "home"
        home.mkdir()
        fake_command(self.bin, "go", 'mkdir -p "$HOME/go" "${XDG_CONFIG_HOME:-$HOME/.config}/go"; case "$*" in "env GOVERSION") echo go1.99.0 ;;\n'
                     '*) while [ "$1" != -o ]; do shift; done; echo "a panel" >"$2" ;; esac')
        with mock.patch.dict(os.environ, {"HOME": str(home), "XDG_CONFIG_HOME": str(home)}):
            self.good("plan", "panel")
            self.good("install", "panel")
        self.assertEqual(list(home.iterdir()), [])

    def test_removing_says_when_the_start_up_files_still_have_copies(self):
        """Seen on a virtual machine: Ubuntu copies settings into its start-up files, and they came back at each start."""
        write(self.root / "boot/initrd.img-7.0.0-1-generic", "")
        others = "seq 1 200000"   # a list as long as the real one, or a pipe that closes early is not noticed
        for listed, said in (("etc/sysctl.d/95-ps4-memory.conf", True), ("etc/udev/rules.d/61-ps4-disk-guard.rules", True), ("usr/lib/tps40422.ko", False), ("etc/udev/rules.d/62-ps4-other.rules", False)):
            with self.subTest(listed):
                write(self.root / "etc/udev/rules.d/62-ps4-other.rules", "of a part that is still installed\n")
                write(self.bin / "lsinitrd", f"#!/bin/sh\necho '-rw-r--r-- 1 root root 96 {listed}'\n{others}\n", 0o755)
                self.good("install", "tuning")
                self.assertEqual("update-initramfs -u -k all" in self.good("remove", "tuning"), said)

    def test_a_samba_password_that_was_replaced_is_not_forgotten_in_silence(self):
        self.assertIn("if it had one already, it is replaced", self.good("plan", "panel"))
        for before, said, order in (("there", True, False), ("missing", False, True)):
            with self.subTest(before):
                self.good("install", "panel")
                write(self.root / "var/lib/ps4-server/before/samba-user", f"{before}\n")
                write(self.root / "var/lib/ps4-server/house-code", "fake-0001-0001\n")
                out = self.good("remove", "panel")
                self.assertEqual("the old one cannot come back" in out, said)
                self.assertEqual("not run: smbpasswd -x" in out, order)

    def test_a_samba_password_that_was_not_replaced_yet_is_not_said_to_be_lost(self):
        """Seen on a virtual machine: a Ctrl-C while the panel was being built."""
        self.good("install", "panel")
        write(self.root / "var/lib/ps4-server/before/samba-user", "there\n")
        self.assertNotIn("the old one cannot come back", self.good("remove", "panel"))

    def test_removing_the_panel_forgets_who_had_entered(self):
        self.good("install", "panel")
        self.assertIn("not run: rm -rf /var/lib/private/ps4-panel /var/lib/ps4-panel\n", self.good("remove", "panel"))

    def test_the_fan_guard_stops_before_the_fan_goes_back(self):
        """The other way round, in danger it would put the maximum again, and nobody would take it away."""
        self.assertRegex(self.good("install", "panel"), r"systemctl enable .*ps4-fan-guard\.service[^\n]*\n(?s:.*)systemctl restart .*ps4-light-fan\.service ps4-fan-guard\.service")
        orders = [line for line in self.good("remove", "panel").splitlines() if re.search(r"--now .*ps4-(fan-guard|light-fan)\.service", line)]
        self.assertEqual(len(orders), 2)
        self.assertTrue(orders[0].endswith("--now ps4-fan-guard.service"), orders)

    def test_every_service_that_it_starts_is_there_with_its_program(self):
        """With one file missing from the list, systemctl would stop the installation half way."""
        units = self.root / "etc/systemd/system"
        for part, some in (("guard", "ps4-disk-guard.service"), ("panel", "ps4-fan-guard.service")):
            with self.subTest(part):
                orders = re.findall(r"systemctl (?:enable|restart|start) (.*)", self.good("install", part))
                named = {word for order in orders for word in order.split() if word.startswith("ps4-")}
                self.assertIn(some, named)
                for name in named:
                    self.assertTrue((units / name).is_file(), name)
        programs = {program for unit in units.glob("ps4-*.service") for program in re.findall(r"^ExecStart=.*?(/usr/local/\S+)", unit.read_text(), re.M)}
        self.assertIn("/usr/local/sbin/ps4-light-fan", programs)
        for program in programs:
            self.assertTrue((self.root / program[1:]).is_file(), program)

    def test_the_panel_brings_python_for_the_fan_guard(self):
        self.assertRegex(self.good("install", "panel"), r"(?m)^   not run: .*apt-get .*install .*\bpython3\b")

    def test_half_an_installation_can_be_removed(self):
        smb = write(self.root / "etc/samba/smb.conf", "[global]\n")
        write(self.root / "etc/avahi", "a file where the folder should be\n")
        self.assertEqual(self.install("install", "panel")[0], 1)
        self.good("remove", "panel")
        self.assertEqual(smb.read_text(), "[global]\n")
        self.assertEqual(set(self.tree()), {"/etc/samba/smb.conf", "/etc/avahi"})

    # The guard and the agents

    def check_guard(self, path, answers=""):
        """guard_check as in a real console, with an invented guard that answers with these words."""
        script = f"set -euo pipefail; ROOT='' WORK='{self.temporary}' HERE='{self.temporary}'\n" \
                 "stop() { echo \"$*\" >&2; exit 1; }; writable_disks_text() { :; }\n" \
                 f". '{REPO}/disk-guard/part.sh'\nguard_check"
        write(self.temporary / "disk-guard/ps4-disk-guard", f"import sys\n{answers}\n")
        done = subprocess.run(["/bin/bash", "-c", script], capture_output=True, text=True, env={"PATH": path})
        self.assertEqual(done.stdout, "")
        return done.returncode, done.stderr

    def test_without_python_it_says_how_to_get_it(self):
        empty = self.temporary / "empty"
        empty.mkdir()
        code, error = self.check_guard(str(empty))
        self.assertEqual(code, 1)
        self.assertIn("sudo apt-get install python3", error)

    def test_a_disk_that_could_not_be_checked_is_not_the_same_as_a_bad_one(self):
        path = os.environ["PATH"]
        self.assertEqual(self.check_guard(path), (0, ""))
        for order, words in (("check-list", "cannot have the console's own disk"), ("check-fstab", "the next start of Linux could stop half way")):
            with self.subTest(order):
                code, error = self.check_guard(path, f"if sys.argv[1] == '{order}': print('/dev/sda1 on /x'); sys.exit(1)")
                self.assertEqual(code, 1)
                self.assertIn(words, error)
                self.assertIn("\n/dev/sda1 on /x\n", error)
                code, error = self.check_guard(path, f"if sys.argv[1] == '{order}': sys.exit(3)")
                self.assertEqual(code, 1)
                self.assertIn("could not be checked", error)
                self.assertNotIn(words, error)

    def test_the_agents_are_not_installed_without_a_clear_yes(self):
        for answer in ("", "\n", "y\n", "no\n"):
            with self.subTest(answer):
                code, out, error = self.install("install", "guard", "agents", answer=answer)
                self.assertEqual(code, 1)
                self.assertIn("an agent that works in a sandbox can leave it", out)
                self.assertIn("Nothing has been changed", error)
                self.assertEqual(self.tree(), {})
        self.good("install", "agents")
        self.assertNotIn("Type yes", self.good("install", "agents", answer=""))   # it was accepted already
        self.good("install", "guard", "panel", "tuning", answer="")

    def test_the_plan_says_what_the_agents_open(self):
        out = self.good("plan", "agents")
        self.assertIn("an agent that works in a sandbox can leave it", out)
        self.assertIn("They are not shared with Tailscale", out)
        self.config.write_text("PS4_SHARE_SCREENS=yes\n")
        self.assertIn("every device in your tailnet can reach the screens", self.good("plan", "agents"))

    def test_the_agents_bring_the_guard_and_it_goes_first(self):
        out = self.good("install", "agents")
        self.assertLess(out.index("== guard"), out.index("== agents"))
        self.assertLess(out.index("restart ps4-disk-guard.service"), out.index("t3os-update-agents.service"))
        self.assertTrue((self.root / "usr/local/sbin/ps4-disk-guard").exists())

    def test_the_screens_are_only_for_the_user_of_the_console(self):
        """Seen on a virtual machine: a second account that signed in first took the main screen."""
        out, back = self.good("install", "agents"), self.good("remove", "agents")
        self.assertIn("not run: as_user systemctl --user enable -q t3os-display.service ", out)
        self.assertIn("not run: as_user systemctl --user disable -q t3os-display.service ", back)
        self.assertNotIn("--global", out + back)

    def test_the_guard_stays_while_the_agents_do(self):
        self.good("install", "agents")
        code, _, error = self.install("remove", "guard")
        self.assertEqual(code, 1)
        self.assertIn("the agents need the guard", error)
        self.assertTrue((self.root / "usr/local/sbin/ps4-disk-guard").exists())
        out = self.good("remove", "guard", "agents")
        self.assertLess(out.index("== agents"), out.index("== guard"))

    def test_only_what_is_installed_can_be_removed(self):
        self.good("install", "guard")
        code, _, error = self.install("remove", "guard", "panel")
        self.assertEqual((code, error), (1, "install.sh: panel is not installed.\n"))
        self.assertTrue((self.root / "usr/local/sbin/ps4-disk-guard").exists())

    def test_files_do_not_belong_to_two_parts(self):
        lists = [self.planned(self.good("plan", part)) for part in PARTS]
        self.assertEqual(sum(map(len, lists)), len(set().union(*lists)))

    @unittest.skipIf(missing("go"), "needs go")
    def test_the_panel_is_built_for_the_console(self):
        (self.bin / "go").unlink()
        fake_command(self.bin, "uname", 'case $1 in -s) echo Linux ;; *) echo x86_64 ;; esac')
        self.good("install", "panel")
        head = (self.root / "usr/local/bin/ps4-panel").read_bytes()[:20]
        self.assertEqual(head[:5], b"\x7fELF\x02")   # 64 bits
        self.assertEqual(head[18], 0x3E)             # x86-64

    def test_an_old_go_is_refused(self):
        fake_command(self.bin, "go", "echo go1.22.3")
        code, _, error = self.install("install", "panel")
        self.assertEqual(code, 1)
        self.assertIn("needs Go 1.26 or newer", error)


if __name__ == "__main__":
    unittest.main()
