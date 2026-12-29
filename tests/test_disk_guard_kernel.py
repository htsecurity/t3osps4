"""ps4-disk-guard against a real kernel: what the invented disks cannot prove.

It needs root, loop devices and device-mapper, so it only runs when it is asked for:
  sudo PS4_KERNEL_TESTS=1 python3 -m unittest tests.test_disk_guard_kernel
It only touches files of a temporary folder and the devices that it creates itself.
"""
import errno
import os
import pathlib
import subprocess
import sys
import tempfile
import time
import unittest
from unittest import mock

from tests.helpers import load

ASKED = os.environ.get("PS4_KERNEL_TESTS") == "1"
SIZE = 64 * 1024 * 1024
SECTOR = 512
SECONDS = 10
MAP = f"ps4guardtest{os.getpid()}"


def run(*command):
    return subprocess.run(command, check=True, capture_output=True, text=True).stdout.strip()


def run_when_free(*command):
    """udev looks at every new device for a moment, and meanwhile it is in use."""
    until = time.monotonic() + SECONDS
    while subprocess.run(command, capture_output=True).returncode != 0:
        if time.monotonic() > until:
            run(*command)   # this one says why
            return
        time.sleep(0.1)


@unittest.skipUnless(ASKED and sys.platform == "linux" and os.geteuid() == 0, "needs root on Linux and PS4_KERNEL_TESTS=1")
class KernelTest(unittest.TestCase):
    """A disk (loop), a map that covers a piece of it, and a file system on the map: the layout of
    a Linux that lives in a file inside the console's disk."""

    def setUp(self):
        self.guard = load("disk-guard/ps4-disk-guard", "ps4_disk_guard_kernel")
        self.system = self.guard.System()
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.folder = pathlib.Path(temporary.name)
        self.disk = self.loop_device(self.folder / "disk", SIZE)
        self.name = os.path.basename(self.disk)
        run("dmsetup", "create", MAP, "--table", f"0 {SIZE // 2 // SECTOR} linear {self.disk} 2048")
        self.addCleanup(run, "dmsetup", "remove", "--retry", MAP)
        run("mkfs.ext4", "-q", f"/dev/mapper/{MAP}")
        self.mounted = self.mount(f"/dev/mapper/{MAP}")

    def loop_device(self, path, size):
        with open(path, "wb") as f:
            f.truncate(size)
        device = run("losetup", "--find", "--show", str(path))
        self.addCleanup(self.close_loop, device)
        return device

    def close_loop(self, device):
        """While udev is still looking at it, the kernel only notes the order, and what is under it stays
        in use. The flag goes first: the kernel keeps it for the next file that gets this loop device."""
        self.system.set_read_only(os.path.basename(device), False)
        run("losetup", "--detach", device)
        file = pathlib.Path(f"/sys/class/block/{os.path.basename(device)}/loop/backing_file")
        until = time.monotonic() + SECONDS
        while file.exists() and time.monotonic() < until:
            time.sleep(0.05)

    def mount(self, device):
        folder = pathlib.Path(tempfile.mkdtemp(dir=self.folder))
        run("mount", device, str(folder))
        self.addCleanup(run_when_free, "umount", str(folder))
        return folder

    def write_first_sector(self, device):
        """The first sector of these disks has nothing in it. The kernel may refuse at the opening or at the writing."""
        fd = os.open(device, os.O_WRONLY | os.O_SYNC)
        try:
            os.write(fd, bytes(SECTOR))
        finally:
            os.close(fd)

    def assert_refused(self, device):
        with self.assertRaises(OSError) as caught:
            self.write_first_sector(device)
        self.assertIn(caught.exception.errno, (errno.EACCES, errno.EPERM, errno.EROFS))

    def test_an_open_map_keeps_writing_over_a_locked_disk(self):
        self.system.set_read_only(self.name)
        self.assertTrue(self.system.is_read_only(self.name))
        self.assert_refused(self.disk)
        (self.mounted / "file").write_bytes(os.urandom(1024 * 1024))
        written = (self.mounted / "file").read_bytes()
        run("sync", "-f", str(self.mounted))
        pathlib.Path("/proc/sys/vm/drop_caches").write_text("3\n")
        self.assertEqual((self.mounted / "file").read_bytes(), written)
        with open("/proc/mounts") as mounts:
            self.assertNotIn(" ro,", next(line for line in mounts if str(self.mounted) in line))
        self.system.set_read_only(self.name, False)
        self.assertFalse(self.system.is_read_only(self.name))
        self.write_first_sector(self.disk)

    def test_the_way_down_from_a_mount_to_its_disk(self):
        name = next(m[0] for m in self.system.mounts() if m[1] == str(self.mounted))
        self.assertEqual(self.system.label(name), f"/dev/mapper/{MAP}")
        self.assertEqual(self.system.slaves(name), [self.name])
        self.assertTrue(self.system.is_mapped(name))

    def test_the_file_system_of_a_loop_file(self):
        inner = os.path.basename(self.loop_device(self.mounted / "linux.img", 8 * 1024 * 1024))
        found = self.system.by_number(self.system.loop_file_device(inner))
        self.assertEqual(self.system.label(found), f"/dev/mapper/{MAP}")

    def test_a_mount_becomes_read_only_unless_it_is_in_use(self):
        with open(self.mounted / "open", "w"):
            self.assertFalse(self.system.remount_read_only(str(self.mounted)))
        self.assertTrue(self.system.remount_read_only(str(self.mounted)))
        with self.assertRaises(OSError):
            (self.mounted / "other").write_text("x")

    def test_swap_on_a_locked_disk_can_be_stopped_with_the_path_of_udev(self):
        device = self.loop_device(self.folder / "swap", 8 * 1024 * 1024)
        name = os.path.basename(device)
        run("mkswap", device)
        self.system.set_read_only(name)
        run("swapon", device)   # the kernel accepts it, and writes there
        self.addCleanup(subprocess.run, ["swapoff", device], capture_output=True)
        self.assertIn(name, self.system.swaps())
        with mock.patch.dict(os.environ, {"PATH": "/usr/local/bin:/usr/bin"}):
            self.assertTrue(self.system.stop_swap(name))
        self.assertNotIn(name, self.system.swaps())

    def test_the_root_of_this_computer_is_found(self):
        plan = self.guard.decide(self.system)
        self.assertTrue(plan.known, plan.warnings)
        self.assertNotIn(plan.root, plan.lock)

    def test_partitions_follow_their_disk(self):
        disk = self.loop_device(self.folder / "parted", SIZE)
        # partx tells the kernel. sfdisk would stop if udev is looking at the disk.
        subprocess.run(["sfdisk", "-q", "--no-reread", "--no-tell-kernel", disk], input=",16M\n,16M\n", text=True, check=True, capture_output=True)
        run("partx", "--update", disk)
        self.addCleanup(run_when_free, "partx", "--delete", disk)
        name = os.path.basename(disk)
        deadline = time.monotonic() + SECONDS
        while len(self.system.partitions(name)) < 2 and time.monotonic() < deadline:
            time.sleep(0.1)
        self.assertEqual(self.system.partitions(name), [f"{name}p1", f"{name}p2"])
        self.assertEqual(self.system.disk_of(f"{name}p2"), name)
        self.system.set_read_only(f"{name}p1")
        self.assert_refused(f"{disk}p1")
        self.write_first_sector(f"{disk}p2")   # its neighbour stays writable
        self.system.set_read_only(name)
        self.assertTrue(self.system.is_read_only(f"{name}p2"))


if __name__ == "__main__":
    unittest.main()
