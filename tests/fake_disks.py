"""A /sys and a /proc with invented disks, for the tests of ps4-disk-guard."""
import os
import pathlib

from tests.helpers import load, write

guard = load("disk-guard/ps4-disk-guard", "ps4_disk_guard")

SATA = "pci0000:00/0000:00:14.2/ata1/host0/target0:0:0/0:0:0:0"
SERVICE = "the service"
USB = "pci0000:00/0000:00:14.7/usb2/2-1/2-1:1.0/host4/target4:0:0/4:0:0:0"


class FakeSystem(guard.System):
    """Reads the invented tree, and notes the orders that would reach the kernel."""

    def __init__(self, folder):
        super().__init__(str(folder))
        self.folder = pathlib.Path(folder)
        self.next_minor = 0
        self.loops = {}        # loop device -> "major:minor" that has its file, or None
        self.paths = {}        # name in /dev -> device
        self.mount_lines = []
        self.remounted = []
        self.stopped = []
        self.called = 0        # times that the service was asked for
        self.locked_before_stopping = None
        self.refuse = set()    # devices that do not accept the order
        self.busy = set()      # places that cannot become read-only, and swaps that cannot stop
        self.drags = {}        # device -> others that become read-only with it
        for name in ("sys/class/block", "sys/dev/block", "proc/self"):
            (self.folder / name).mkdir(parents=True)

    # Building

    def _device(self, name, place, ro):
        number = f"{8 if place.startswith('devices/pci') else 253}:{self.next_minor}"
        self.next_minor += 1
        folder = self.folder / "sys" / place
        write(folder / "dev", number + "\n")
        write(folder / "ro", f"{int(ro)}\n")
        (self.folder / "sys/class/block" / name).symlink_to(folder)
        (self.folder / "sys/dev/block" / number).symlink_to(folder)
        self.paths[f"/dev/{name}"] = name
        return folder

    def disk(self, name, partitions=(), bus=SATA, removable=False, kind="0", ro=False):
        place = f"devices/{bus}/{name}/block/{name}"
        folder = self._device(name, place, ro)
        write(folder / "removable", f"{int(removable)}\n")
        write(folder / "device/type", kind + "\n")
        for number in partitions:
            part = f"{name}{'p' if name[-1].isdigit() else ''}{number}"
            write(self._device(part, f"{place}/{part}", ro) / "partition", f"{number}\n")

    def _virtual(self, name, ro=False):
        folder = self._device(name, f"devices/virtual/block/{name}", ro)
        (folder / "slaves").mkdir()
        return folder

    def mapped(self, name, label, *slaves):
        folder = self._virtual(name)
        write(folder / "dm/name", label + "\n")
        self.paths[f"/dev/mapper/{label}"] = name
        self._stack(folder, slaves)

    def raid(self, name, *slaves):
        folder = self._virtual(name)
        write(folder / "md/level", "raid1\n")
        self._stack(folder, slaves)

    def _stack(self, folder, slaves):
        for slave in slaves:
            (folder / "slaves" / slave).symlink_to(self.folder / "sys/class/block" / slave)

    def loop(self, name, on):
        folder = self._virtual(name)
        write(folder / "loop/backing_file", "/a/path/of/the/start-up/program\n")
        self.loops[name] = self.number(on) if on else "0:41"

    def unused(self, name):
        self._virtual(name)

    def number(self, name):
        return self.attribute(name, "dev")

    def mount(self, place, device=None, number=None, source=None, kind="ext4", write_access=True):
        source = source or (self.label(device) if device else "none")
        self.mount_lines.append(f"36 35 {number or self.number(device)} / {place} rw,noatime shared:1 - {kind} {source} "
                                f"{'rw' if write_access else 'ro'},errors=remount-ro")
        write(self.folder / "proc/self/mountinfo", "\n".join(self.mount_lines) + "\n")

    def swap(self, *paths):
        self.swap_paths = paths
        write(self.folder / "proc/swaps", "\n".join(["Filename Type Size Used Priority", *(f"{path} partition 1000 0 -2" for path in paths)]) + "\n")

    # What the real one asks the kernel

    def loop_file_device(self, name):
        return self.loops[name]

    def by_path(self, path):
        return self.paths.get(path)

    def set_read_only(self, name, value=True):
        if name in self.refuse:
            raise PermissionError(1, "Operation not permitted")
        for device in (name, *self.drags.get(name, ())):
            write(self.folder / "sys/class/block" / device / "ro", f"{int(value)}\n")

    def remount_read_only(self, place):
        self.remounted.append(place)
        return place not in self.busy

    def stop_swap(self, name):
        self.locked_before_stopping = self.locked()
        self.stopped.append(name)
        if name not in self.busy:
            self.swap(*(path for path in self.swap_paths if self.paths.get(path) != name))
        return name not in self.busy

    def call_service(self):
        self.called += 1
        return SERVICE not in self.busy

    def locked(self):
        return {name for name in os.listdir(self.block) if self.is_read_only(name)}
