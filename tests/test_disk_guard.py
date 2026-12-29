"""ps4-disk-guard: which disks it locks, on invented consoles."""
import contextlib
import io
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
        self.assertEqual(self.decide(), {"nvme0n1p1", "nvme1n1", "nvme1n1p1"})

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
        self.system.disk("sda", (1, 2))
        self.system.mapped("dm-0", "crypt", "sda2")
        self.system.mount("/", "dm-0")
        self.assertEqual(self.decide(), {"sda", "sda1", "sda2"})

    def test_raid_is_not_trusted_to_keep_writing_and_stays_open(self):
        self.system.disk("sda", (1, 2))
        self.system.disk("sdb", (1, 2))
        self.system.raid("md0", "sda2", "sdb2")
        self.system.mount("/", "md0")
        self.assertEqual(self.decide(), {"sda1", "sdb1"})

    def test_a_device_used_in_both_ways_stays_writable(self):
        self.system.disk("sda", (1,))
        self.system.mapped("dm-0", "map", "sda1")
        self.system.raid("md0", "dm-0", "sda1")
        self.system.mount("/", "md0")
        self.assertEqual(self.decide(), set())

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

    def test_plan_changes_nothing(self):
        self.usb_console()
        code, text, words = self.run_main("plan")
        self.assertEqual((code, words, self.system.locked()), (0, {}, set()))
        self.assertRegex(text, r"/dev/sda27 +will be read-only")
        self.assertRegex(text, r"/dev/sdb2 +stays writable: USB disk of this Linux")

    def test_wrong_words(self):
        for words in ([], ["unlock"], ["apply", "file"], ["plan", "file", "file"]):
            self.assertEqual(self.run_main(*words)[0], 2)

    def test_fstab_that_needs_a_locked_disk(self):
        self.usb_console()
        self.system.disk("sdc", (1, 2), bus=USB)
        self.system.paths |= {"/dev/disk/by-uuid/11-22": "sdc1", "/dev/disk/by-label/swap": "sdc2", "/dev/disk/by-uuid/33": "sdb1"}
        write(self.system.folder / "etc/fstab", "\n".join((
            "# a comment", "UUID=11-22 /srv/films ext4 defaults 0 2", 'LABEL="swap" none swap sw 0 0', "UUID=33 /boot vfat defaults 0 1",
            "/dev/sda27 /old ext4 noauto 0 0", "/dev/sda5 /look ext4 ro,nofail 0 0", "tmpfs /tmp tmpfs defaults 0 0", "short line")))
        code, text, _ = self.run_main("check-fstab")
        self.assertEqual(code, 1)
        self.assertEqual(text.splitlines(), [f"{place} in /etc/fstab writes to a disk that would be locked"
                                             for place in ("/srv/films (UUID=11-22)", 'none (LABEL="swap")')])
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
        rules = (REPO / "disk-guard/61-ps4-disk-guard.rules").read_text()
        self.assertIn('RUN+="/usr/local/sbin/ps4-disk-guard apply"', rules)


if __name__ == "__main__":
    unittest.main()
