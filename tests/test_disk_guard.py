"""ps4-disk-guard: which disks it locks, on invented consoles."""
import contextlib
import io
import os
import subprocess
import sys
import tempfile
import unittest
from unittest import mock

from tests.fake_disks import USB, FakeSystem, guard
from tests.helpers import REPO, read_words, write

CONSOLE = range(1, 28)   # the 27 partitions of a PlayStation 4
INTERNAL = {"sda", *(f"sda{n}" for n in CONSOLE)}


class DiskGuardTest(unittest.TestCase):
    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.system = FakeSystem(folder.name)

    def decide(self, *allowed):
        self.plan = guard.decide(self.system, allowed)
        return set(self.plan.lock)

    def apply(self, *allowed):
        self.decide(*allowed)
        return guard.apply(self.system, self.plan)

    def usb_console(self):
        """The usual one: the console's disk and Ubuntu on a USB stick."""
        self.system.disk("sda", CONSOLE)
        self.system.disk("sdb", (1, 2), bus=USB, removable=True)
        self.system.mount("/", "sdb2")

    def inside_the_disk(self):
        """Linux in a file of the console's disk, reached through a map of its blocks: encryption
        on partition 27, and on top of it a map that only covers the file."""
        self.system.disk("sda", CONSOLE)
        self.system.mapped("dm-0", "ps4hdd", "sda27")
        self.system.mapped("dm-1", "linuxroot", "dm-0")
        self.system.mount("/", "dm-1")

    # Linux on USB

    def test_linux_on_a_usb_stick_locks_the_whole_console_disk(self):
        self.usb_console()
        self.assertEqual(self.decide(), INTERNAL)
        self.assertEqual((self.plan.place, self.plan.exposed, self.plan.warnings), ("usb", [], []))
        self.assertEqual(self.apply(), [])
        self.assertEqual(self.system.locked(), INTERNAL)

    def test_linux_on_a_usb_ssd_that_calls_itself_fixed_is_left_alone(self):
        self.system.disk("sda", CONSOLE)
        self.system.disk("sdb", (1, 2), bus=USB)
        self.system.mount("/", "sdb2")
        self.assertEqual(self.decide(), INTERNAL)
        self.assertEqual(set(self.plan.keep), {"sdb", "sdb1", "sdb2"})

    def test_the_console_disk_can_have_any_letter(self):
        self.system.disk("sda", (1, 2), bus=USB, removable=True)
        self.system.disk("sdb", CONSOLE)
        self.system.mount("/", "sda2")
        self.assertEqual(self.decide(), {"sdb", *(f"sdb{n}" for n in CONSOLE)})

    def test_a_map_that_the_start_up_program_left_open_is_locked_too(self):
        self.usb_console()
        self.system.mapped("dm-0", "ps4hdd", "sda27")
        self.assertEqual(self.decide(), INTERNAL | {"dm-0"})

    def test_a_mount_that_can_write_becomes_read_only_first(self):
        self.usb_console()
        self.system.mapped("dm-0", "ps4hdd", "sda27")
        self.system.mount("/ps4hdd", "dm-0", kind="ufs")
        self.system.mount("/ps4hdd/other", "dm-0", kind="ufs", write_access=False)
        self.assertEqual(self.apply(), [])
        self.assertEqual(self.system.remounted, ["/ps4hdd"])

    def test_a_mount_in_use_is_reported_and_the_disk_is_locked_anyway(self):
        self.usb_console()
        self.system.mount("/games\\040disk", "sda27")
        self.system.busy = {"/games disk"}
        problems = self.apply()
        self.assertEqual(len(problems), 1)
        self.assertIn("/games disk was already mounted for writing from /dev/sda27", problems[0])
        self.assertEqual(self.system.locked(), INTERNAL)

    def test_removable_sticks_stay_writable_and_fixed_usb_disks_do_not(self):
        self.usb_console()
        self.system.disk("sdc", (1,), bus=USB.replace("2-1", "2-2"), removable=True)
        self.system.disk("sdd", (1,), bus=USB.replace("2-1", "2-3"))
        self.assertEqual(self.decide(), INTERNAL | {"sdd", "sdd1"})

    def test_an_internal_disk_that_says_that_it_is_removable_is_locked(self):
        self.system.disk("sda", CONSOLE, removable=True)
        self.system.disk("sdb", (1, 2), bus=USB)
        self.system.mount("/", "sdb2")
        self.assertEqual(self.decide(), INTERNAL)

    def test_a_playstation_disk_in_a_usb_case_is_locked(self):
        self.usb_console()
        self.system.disk("sdc", CONSOLE, bus=USB, removable=True)
        self.assertEqual(self.decide(), INTERNAL | {"sdc", *(f"sdc{n}" for n in CONSOLE)})

    def test_disc_drives_and_devices_in_memory_are_ignored(self):
        self.usb_console()
        self.system.disk("sr0", removable=True, kind="5")
        self.system.unused("loop0")
        self.system.unused("zram0")
        self.system.loop("loop1", "sdb2")   # such as a snap
        self.system.loop("loop2", None)     # a file in memory
        self.assertEqual(self.decide(), INTERNAL)

    def test_a_loop_device_on_a_locked_disk_is_locked(self):
        self.usb_console()
        self.system.loop("loop0", "sda5")
        self.assertEqual(self.decide(), INTERNAL | {"loop0"})

    def test_nvme_names(self):
        self.system.disk("nvme0n1", (1, 2))
        self.system.disk("nvme1n1", (1,))
        self.system.mount("/", "nvme0n1p2")
        self.assertEqual(self.decide(), {"nvme1n1", "nvme1n1p1"})

    def test_a_fixed_disk_that_is_only_of_linux_keeps_its_boot_and_its_swap(self):
        """Seen on a virtual machine: with /boot locked, the kernel could not be updated."""
        self.system.disk("sda", CONSOLE)
        self.system.disk("sdb", (1, 13, 15))
        self.system.mount("/", "sdb1")
        self.system.mount("/boot", "sdb13")
        self.assertEqual(self.decide(), INTERNAL)
        self.assertEqual((self.plan.place, self.plan.exposed, self.plan.warnings), ("internal", [], []))
        self.assertEqual(self.apply(), [])
        self.assertEqual(self.system.remounted, [])

    # Linux inside the console's disk

    def test_linux_in_a_mapped_file_locks_the_disk_and_every_map_but_its_own(self):
        self.inside_the_disk()
        self.assertEqual(self.decide(), INTERNAL | {"dm-0"})
        self.assertEqual(set(self.plan.keep), {"dm-1"})
        self.assertEqual((self.plan.place, self.plan.exposed, self.plan.warnings), ("internal", [], []))
        self.assertEqual(self.apply(), [])
        self.assertNotIn("dm-1", self.system.locked())

    def test_the_same_disk_behind_a_usb_bridge(self):
        self.system.disk("sda", CONSOLE, bus=USB)
        self.system.mapped("dm-0", "ps4hdd", "sda27")
        self.system.mapped("dm-1", "linuxroot", "dm-0")
        self.system.mount("/", "dm-1")
        self.assertEqual(self.decide(), INTERNAL | {"dm-0"})
        self.assertEqual(self.plan.place, "internal")

    def test_with_linux_inside_other_disks_are_locked_and_sticks_are_not(self):
        self.inside_the_disk()
        self.system.disk("sdb", (1,), bus=USB, removable=True)
        self.system.disk("sdc", (1,), bus=USB)
        self.assertEqual(self.decide(), INTERNAL | {"dm-0", "sdc", "sdc1"})

    def test_linux_in_a_loop_file_keeps_the_file_system_that_carries_it(self):
        self.system.disk("sda", CONSOLE)
        self.system.mapped("dm-0", "ps4hdd", "sda27")
        self.system.loop("loop0", "dm-0")
        self.system.mount("/", "loop0")
        self.assertEqual(self.decide(), INTERNAL)
        self.assertEqual(set(self.plan.keep), {"dm-0", "loop0"})
        self.assertEqual(self.plan.exposed, ["dm-0"])
        self.assertIn("/dev/mapper/ps4hdd stays writable", self.plan.warnings[0])

    def test_linux_in_a_loop_file_of_a_plain_partition_locks_the_others(self):
        self.system.disk("sda", CONSOLE)
        self.system.loop("loop0", "sda27")
        self.system.mount("/", "loop0")
        self.assertEqual(self.decide(), INTERNAL - {"sda", "sda27"})
        self.assertEqual(set(self.plan.exposed), {"sda", "sda27"})

    def test_linux_on_a_partition_of_the_console_disk_locks_the_others(self):
        self.system.disk("sda", CONSOLE)
        self.system.mount("/", "sda13")
        self.assertEqual(self.decide(), INTERNAL - {"sda", "sda13"})
        self.assertEqual(self.plan.exposed, ["sda"])   # the whole disk would take its partitions with it

    def test_encrypted_linux_on_a_partition(self):
        self.system.disk("sda", CONSOLE)
        self.system.mapped("dm-0", "crypt", "sda2")
        self.system.mount("/", "dm-0")
        self.assertEqual(self.decide(), INTERNAL)

    def test_a_root_disk_without_partitions_to_look_at_is_locked_under_the_map(self):
        self.system.disk("sda")
        self.system.mapped("dm-0", "ps4hdd", "sda")
        self.system.mapped("dm-1", "linuxroot", "dm-0")
        self.system.mount("/", "dm-1")
        self.assertEqual(self.decide(), {"sda", "dm-0"})

    def test_raid_is_not_trusted_to_keep_writing_and_stays_open(self):
        self.system.disk("sda", CONSOLE)
        self.system.disk("sdb", CONSOLE)
        self.system.raid("md0", "sda2", "sdb2")
        self.system.mount("/", "md0")
        others = {f"{disk}{n}" for disk in ("sda", "sdb") for n in CONSOLE if n != 2}
        self.assertEqual(self.decide(), others)

    def test_a_device_used_in_both_ways_stays_writable(self):
        self.system.disk("sda", CONSOLE)
        self.system.mapped("dm-0", "map", "sda1")
        self.system.raid("md0", "dm-0", "sda1")
        self.system.mount("/", "md0")
        self.assertEqual(self.decide(), INTERNAL - {"sda", "sda1"})

    # btrfs shows numbers that are not of any disk

    def test_btrfs_is_found_by_its_source(self):
        self.system.disk("sda", CONSOLE)
        self.system.disk("sdb", (1, 2), bus=USB)
        self.system.mount("/", number="0:31", source="/dev/sdb2", kind="btrfs")
        self.assertEqual(self.decide(), INTERNAL)

    def test_every_disk_of_a_btrfs_root_stays_writable(self):
        for name in ("sda", "sdb", "sdc"):
            self.system.disk(name, (1,))
        for name in ("sda1", "sdb1"):
            write(self.system.folder / "sys/fs/btrfs/0000/devices" / name, "")
        self.system.mount("/", number="0:31", source="/dev/sda1", kind="btrfs")
        self.assertEqual(self.decide(), {"sdc", "sdc1"})

    # In doubt, nothing

    def assert_nothing_locked(self, reason):
        self.assertEqual(self.decide(), set())
        self.assertFalse(self.plan.known)
        self.assertIn("NOTHING IS LOCKED", self.plan.warnings[0])
        self.assertIn(reason, self.plan.warnings[0])
        guard.apply(self.system, self.plan)
        self.assertEqual(self.system.locked(), set())

    def test_a_root_without_a_disk(self):
        self.system.disk("sda", CONSOLE)
        self.system.mount("/", number="0:25", source="overlay", kind="overlay")
        self.assert_nothing_locked("overlay")

    def test_no_root_at_all(self):
        self.system.disk("sda", CONSOLE)
        self.assert_nothing_locked("mountinfo")

    def test_a_loop_file_that_nobody_knows_where_it_is(self):
        self.system.disk("sda", CONSOLE)
        self.system.loop("loop0", None)
        self.system.mount("/", "loop0")
        self.assert_nothing_locked("the file of loop0")

    def test_a_user_who_cannot_look_is_told_to_use_sudo(self):
        self.system.disk("sda", CONSOLE)
        self.system.loop("loop0", "sda27")
        self.system.mount("/", "loop0")
        write(self.system.folder / "dev/loop0", "")
        ask = guard.System.loop_file_device.__get__(self.system)   # the real one: the invented computer has its own
        with (mock.patch.object(self.system, "loop_file_device", ask),
              mock.patch.object(guard.os, "open", side_effect=PermissionError(13, "Permission denied")), mock.patch.object(guard.os, "geteuid") as who):
            who.return_value = 1000
            text = self.run_main("plan")[1]
            self.assertIn("Repeat the order with sudo", text)
            self.assertNotIn("NOTHING IS LOCKED", text)
            who.return_value = 0   # for root there is no other way to know
            self.assertIn("NOTHING IS LOCKED: cannot ask loop0 for its file: Permission denied", self.run_main("plan")[1])

    def test_a_map_with_nothing_under_it(self):
        self.system.disk("sda", CONSOLE)
        self.system.mapped("dm-0", "strange")
        self.system.mount("/", "dm-0")
        self.assert_nothing_locked("/dev/mapper/strange")

    def test_the_last_mount_on_the_root_counts(self):
        self.usb_console()
        self.system.mount_lines.insert(0, "1 1 0:2 / / rw - rootfs rootfs rw")
        self.system.mount("/boot", "sdb1")
        self.assertEqual(self.decide(), INTERNAL)

    # Exceptions

    def test_a_disk_named_by_the_owner_stays_writable_with_its_partitions(self):
        self.usb_console()
        self.system.disk("sdc", (1, 2), bus=USB)
        self.system.paths["/dev/disk/by-id/usb-films"] = "sdc"
        self.assertEqual(self.decide("/dev/disk/by-id/usb-films"), INTERNAL)
        self.assertEqual(self.plan.warnings, [])

    def test_a_partition_named_by_the_owner_opens_only_that_one(self):
        self.usb_console()
        self.system.disk("sdc", (1, 2), bus=USB)
        self.assertEqual(self.decide("/dev/sdc2"), INTERNAL | {"sdc1"})
        self.assertIn("the disk as a whole stays writable too", self.plan.warnings[0])

    def test_the_disk_of_a_playstation_cannot_be_an_exception(self):
        self.usb_console()
        self.system.disk("sdc", CONSOLE, bus=USB)   # another one, in a USB case
        others = {"sdc", *(f"sdc{n}" for n in CONSOLE)}
        for name in ("/dev/sda", "/dev/sda5", "/dev/sda27", "/dev/sdc"):
            with self.subTest(name):
                self.assertEqual(self.decide(name), INTERNAL | others)
                self.assertEqual(self.plan.refused, [name])
                self.assertIn("disk of a PlayStation", self.plan.warnings[0])

    def test_naming_the_console_disk_leaves_it_locked_and_says_so(self):
        self.usb_console()
        code, text, words = self.run_main("apply", exceptions=["/dev/sda"])
        self.assertEqual((code, words["disk-guard"], self.system.locked()), (0, "locked", INTERNAL))
        self.assertIn("/dev/sda is in writable-disks, but it is the disk of a PlayStation", text)
        self.assertIn("Careful", self.run_main("plan", exceptions=["/dev/sda"])[1])
        code, text, _ = self.run_main("check-list", exceptions=["/dev/sda5"])
        self.assertEqual((code, text), (1, "/dev/sda5 is the disk of a PlayStation\n"))
        self.system.disk("sdc", (1,), bus=USB)
        self.assertEqual(self.run_main("check-list", exceptions=["/dev/sdc"])[:2], (0, ""))

    def test_a_map_that_writes_through_to_the_console_disk_is_never_all_well(self):
        self.usb_console()
        self.system.mapped("dm-0", "ps4hdd", "sda27")
        code, text, words = self.run_main("apply", exceptions=["/dev/mapper/ps4hdd"])
        self.assertEqual((code, words["disk-guard"]), (0, "partial"))
        self.assertIn("/dev/mapper/ps4hdd stays writable, because writable-disks names it", text)

    def test_a_map_named_by_the_owner(self):
        self.inside_the_disk()
        self.system.mapped("dm-2", "linuxhome", "dm-0")
        self.assertEqual(self.decide(), INTERNAL | {"dm-0", "dm-2"})
        self.assertEqual(self.decide("/dev/mapper/linuxhome"), INTERNAL | {"dm-0"})

    def test_an_exception_that_was_locked_before_it_had_a_name_is_opened_again(self):
        self.usb_console()
        self.system.disk("sdc", (1,), bus=USB)
        self.apply("/dev/disk/by-id/usb-films")
        self.assertIn("not connected", self.plan.warnings[0])
        self.assertIn("sdc1", self.system.locked())
        self.system.paths["/dev/disk/by-id/usb-films"] = "sdc"
        self.assertEqual(self.apply("/dev/disk/by-id/usb-films"), [])
        self.assertEqual(self.system.locked(), INTERNAL)

    def test_the_list_of_exceptions(self):
        path = write(self.system.folder / "list", "# films\n/dev/disk/by-id/a\n\n  /dev/disk/by-id/b  \n")
        self.assertEqual(guard.writable_disks(path), ["/dev/disk/by-id/a", "/dev/disk/by-id/b"])
        self.assertEqual(guard.writable_disks(self.system.folder / "missing"), [])

    # Applying

    def test_repeating_it_asks_nothing_again(self):
        self.inside_the_disk()
        self.apply()
        with mock.patch.object(self.system, "set_read_only", side_effect=AssertionError("asked again")):
            self.assertEqual(self.apply(), [])

    def test_a_disk_that_refuses_is_reported_and_the_rest_is_locked(self):
        self.usb_console()
        self.system.refuse = {"sda9"}
        self.assertEqual(self.apply(), ["/dev/sda9 could not be locked: Operation not permitted"])
        self.assertEqual(self.system.locked(), INTERNAL - {"sda9"})

    def test_a_kernel_that_ignores_the_order_is_reported(self):
        self.usb_console()
        with mock.patch.object(self.system, "set_read_only"):
            self.assertEqual(len(self.apply()), len(INTERNAL))

    def test_if_the_root_became_read_only_its_disk_is_opened_again(self):
        self.inside_the_disk()
        self.system.disk("sdb", (1,), bus=USB)
        self.system.drags = {"dm-0": ["dm-1"]}   # no kernel is known to do this
        problems = self.apply()
        self.assertIn("made the system itself read-only", problems[-1])
        self.assertEqual(self.system.locked(), {"sdb", "sdb1", *(f"sda{n}" for n in range(1, 27))})

    # Swap, which the kernel goes on writing to a locked disk

    def test_swap_on_a_locked_disk_is_stopped_after_locking(self):
        self.usb_console()
        self.assertEqual(self.run_main("apply")[0], 0)   # without /proc/swaps
        self.system.swap("/dev/sda6", "/dev/sdb1", "/swapfile")
        self.system.disk("sdc", (1,), bus=USB)
        code, _, words = self.run_main("apply")
        self.assertEqual((code, words["disk-guard"], self.system.stopped), (0, "locked", ["sda6"]))
        self.assertEqual(self.system.locked_before_stopping, INTERNAL | {"sdc", "sdc1"})   # to empty it can take minutes
        self.system.swap("/dev/sda6")
        self.system.busy = {"sda6"}
        code, text, words = self.run_main("apply")
        self.assertEqual((code, words["disk-guard"]), (1, "partial"))
        self.assertIn("/dev/sda6 is in use as swap", text)

    def test_a_new_disk_is_locked_although_there_is_no_swapoff(self):
        """Seen on a virtual machine: udev's PATH has no /usr/sbin. The guard stopped there, and the new disk stayed open."""
        self.usb_console()
        self.system.swap("/dev/sda6")
        nothing = {"PATH": str(self.system.folder)}
        for order in ("new-disk", "apply"):
            with (self.subTest(order), mock.patch.object(guard, "PROGRAMS", nothing), mock.patch.dict(os.environ, nothing),
                  mock.patch.object(FakeSystem, "stop_swap", guard.System.stop_swap), mock.patch.object(FakeSystem, "call_service", guard.System.call_service)):
                name = {"new-disk": "sdc", "apply": "sdd"}[order]
                self.system.disk(name, (1,), bus=USB)
                code, text, words = self.run_main(order)
                self.assertEqual((code, words["disk-guard"]), (1, "partial"))
                self.assertIn("/dev/sda6 is in use as swap", text)
                self.assertEqual("ps4-disk-guard-again.service could not be started" in text, order == "new-disk")
                self.assertLessEqual(INTERNAL | {name, f"{name}1"}, self.system.locked())

    def test_from_udev_a_service_stops_the_swap_and_the_mounts(self):
        self.usb_console()
        self.assertEqual(self.run_main("new-disk")[0], 0)
        self.assertEqual(self.system.called, 0)
        self.system.swap("/dev/sda6")
        self.system.disk("sdc", bus=USB)
        self.assertEqual(self.run_main("new-disk")[2]["disk-guard"], "partial")   # until the service ends
        self.assertEqual((self.system.called, self.system.stopped), (1, []))
        self.run_main("new-disk")   # an attempt to stop it that fails is a new event for udev, and must not call it again
        self.assertEqual(self.system.called, 1)
        self.system.swap()
        self.system.mount("/games", "sda27")
        self.system.disk("sdd", bus=USB)
        self.assertEqual(self.run_main("new-disk")[2]["disk-guard"], "partial")
        self.assertEqual((self.system.called, self.system.remounted), (2, []))

    # The program

    def run_main(self, *arguments, exceptions=()):
        out, error, run = io.StringIO(), io.StringIO(), self.system.folder / "run"
        listed = write(self.system.folder / "exceptions", "\n".join(exceptions))
        with (mock.patch.object(guard, "System", lambda: self.system), mock.patch.object(guard, "RUN", str(run)),
              mock.patch.object(guard, "EXCEPTIONS", str(listed)), contextlib.redirect_stdout(out), contextlib.redirect_stderr(error)):
            code = guard.main(list(arguments))
        return code, out.getvalue() + error.getvalue(), read_words(run)

    def test_what_it_leaves_for_the_menu_and_the_panel(self):
        self.usb_console()
        code, _, words = self.run_main("apply")
        self.assertEqual((code, words), (0, {"disk-guard": "locked", "root-disk": "usb"}))
        self.system.set_read_only("sda9", False)
        self.system.refuse = {"sda9"}
        code, text, words = self.run_main("apply")
        self.assertEqual((code, words["disk-guard"]), (1, "partial"))
        self.assertIn("/dev/sda9 could not be locked", text)

    def test_a_disk_that_has_to_stay_open_is_partial_and_not_a_failure(self):
        self.system.disk("sda", CONSOLE)
        self.system.mount("/", "sda13")
        code, text, words = self.run_main("apply")
        self.assertEqual((code, words), (0, {"disk-guard": "partial", "root-disk": "internal"}))
        self.assertIn("/dev/sda stays writable", text)

    def test_doubt_is_a_failure_that_says_so(self):
        self.system.disk("sda", CONSOLE)
        code, text, words = self.run_main("apply")
        self.assertEqual((code, words), (1, {"disk-guard": "unknown"}))
        self.assertIn("NOTHING IS LOCKED", text)

    def test_names_in_another_encoding_do_not_stop_it(self):
        self.usb_console()
        self.system.mount("/games", "sda27")
        info = self.system.folder / "proc/self/mountinfo"
        # Any user can make one of these with FUSE: Latin-1, and line breaks of other systems.
        odd = b"40 35 0:50 / /home/x/a\xf1o\rb\xe2\x80\xa8c rw - fuse.x x rw\n"
        strange = info.read_bytes().replace(b"/games", b"/games\xf1")
        info.write_bytes(odd + strange)
        write(self.system.folder / "etc/fstab", "")
        (self.system.folder / "etc/fstab").write_bytes(b"# a\xf1o\n/dev/sda5 /a\xf1o ext4 defaults 0 0\n")
        self.assertEqual([m[1] for m in self.system.mounts()][0].encode("utf-8", "surrogateescape"), b"/home/x/a\xf1o\rb\xe2\x80\xa8c")
        self.system.busy = {os.fsdecode(b"/games\xf1")}
        code, _, words = self.run_main("apply")
        self.assertEqual((code, words["disk-guard"], self.system.locked()), (1, "partial", INTERNAL))
        self.assertEqual(self.run_main("check-fstab")[0], 1)

    def test_strange_names_can_be_printed(self):
        text = "import importlib.machinery, importlib.util, sys\nl = importlib.machinery.SourceFileLoader('g', sys.argv[1])\n" \
               "g = importlib.util.module_from_spec(importlib.util.spec_from_loader('g', l))\nsys.dont_write_bytecode = True\nl.exec_module(g)\n" \
               "def fail(*a): raise ValueError('a\\udcf1o')\ng.decide = fail\nsys.exit(g.main(['check-fstab']))"
        done = subprocess.run([sys.executable, "-I", "-c", text, REPO / "disk-guard/ps4-disk-guard"], capture_output=True)
        self.assertEqual(done.returncode, 3, done.stderr)
        self.assertIn(b"ValueError: a\\udcf1o", done.stderr)

    def test_if_it_breaks_it_says_so_and_never_that_all_is_well(self):
        self.usb_console()
        self.run_main("apply")
        with mock.patch.object(guard, "decide", side_effect=ValueError("something new")):
            code, text, words = self.run_main("apply")
            self.assertEqual((code, words["disk-guard"]), (1, "unknown"))
            self.assertIn("it stopped half way, and some disks may be writable: ValueError: something new", text)
            for order in ("check-fstab", "check-list", "plan"):
                self.assertEqual(self.run_main(order)[0], 3)

    def test_the_word_is_unknown_until_it_finishes(self):
        self.usb_console()
        self.run_main("apply")
        seen = []
        real = guard.decide
        with mock.patch.object(guard, "decide", side_effect=lambda *a: (seen.append(read_words(self.system.folder / "run")["disk-guard"]), real(*a))[1]):
            words = self.run_main("apply")[2]
        self.assertEqual((seen, words["disk-guard"]), (["unknown"], "locked"))

    def test_plan_changes_nothing(self):
        self.usb_console()
        code, text, words = self.run_main("plan")
        self.assertEqual((code, words, self.system.locked()), (0, {}, set()))
        self.assertRegex(text, r"/dev/sda27 +will be read-only")
        self.assertRegex(text, r"/dev/sdb2 +stays writable: the disk of this Linux")

    def test_wrong_words(self):
        for words in ([], ["unlock"], ["apply", "file"], ["new-disk", "file"], ["plan", "file", "file"]):
            self.assertEqual(self.run_main(*words)[0], 2)

    def test_fstab_that_needs_a_locked_disk(self):
        self.usb_console()
        self.system.disk("sdc", (1, 2), bus=USB)
        self.system.paths |= {"/dev/disk/by-uuid/11-22": "sdc1", "/dev/disk/by-label/swap": "sdc2", "/dev/disk/by-uuid/33": "sdb1"}
        write(self.system.folder / "etc/fstab", "\n".join((
            "# a comment", "UUID=11-22 /srv/films ext4 defaults 0 2", 'LABEL="swap" none swap sw 0 0', "UUID=33 /boot vfat defaults 0 1",
            "/dev/sda27 /old ext4 noauto 0 0", "/dev/sda6 /srv/other ext4 defaults,nofail 0 2", "/dev/sda5 /look ext4 ro,nofail 0 0", "/dev/sda7 none swap nofail 0 0", "/dev/sda8 none swap noauto 0 0",
            "tmpfs /tmp tmpfs defaults 0 0", "short line")))
        code, text, _ = self.run_main("check-fstab")
        self.assertEqual(code, 1)
        self.assertEqual(text.splitlines(), [f"{place} in /etc/fstab writes to a disk that would be locked"
                                             for place in ("/srv/films (UUID=11-22)", 'none (LABEL="swap")', "none (/dev/sda7)")])
        write(self.system.folder / "etc/fstab", "UUID=11-22 /srv/films ext4 defaults 0 2\n")
        self.assertEqual(self.run_main("check-fstab", exceptions=["/dev/sdc"])[:2], (0, ""))
        other = write(self.system.folder / "other", "/dev/sdc\n")
        self.assertEqual(self.run_main("check-fstab", str(other))[:2], (0, ""))

    # Numbers and files

    def test_device_numbers_of_the_kernel(self):
        self.assertEqual(guard.device_number(0x0801), "8:1")
        self.assertEqual(guard.device_number(0xFD03), "253:3")
        self.assertEqual(guard.device_number(0x100805), "8:261")

    def test_it_runs_before_any_other_file_system_and_on_every_new_disk(self):
        unit = (REPO / "disk-guard/ps4-disk-guard.service").read_text()
        self.assertIn("Before=local-fs-pre.target sysinit.target", unit)
        self.assertIn("ExecStart=/usr/local/sbin/ps4-disk-guard apply", unit)
        again = (REPO / "disk-guard" / guard.AGAIN).read_text()
        self.assertIn("ExecStart=/usr/local/sbin/ps4-disk-guard apply", again)
        self.assertRegex(again, "After=.* swap.target\n")
        rules = (REPO / "disk-guard/61-ps4-disk-guard.rules").read_text()
        self.assertIn('RUN+="/usr/local/sbin/ps4-disk-guard new-disk"', rules)
        self.assertIn('TEST!="/usr/local/sbin/ps4-disk-guard", GOTO="ps4_disk_guard_end"', rules)   # a copy of it in the start-up files


if __name__ == "__main__":
    unittest.main()
