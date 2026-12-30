"""The panel on this computer, with an invented console behind it: to look at its pages without a PS4.

    make example                     or: python3 -m tests.example_console [--port N] [--without-gpu] [--hot]

It writes a small /proc and /sys in a temporary folder, moves their numbers all the time, and starts the
panel on them. Nothing in it comes from a real machine, except the space of the disk and which services answer, which are those of
this computer. The charts need five minutes to fill up. It ends with Ctrl+C and leaves nothing behind.
On Linux there is no graphics: there the panel asks a real chip, and an invented one cannot answer."""
import argparse
import math
import os
import pathlib
import random
import signal
import subprocess
import sys
import tempfile
import time

from tests.helpers import REPO, write

CODE = "example-code-1"
CORES = 8
TICKS = 100          # that the kernel counts each second, in each core
SECTOR = 512
KIB_OF_MEMORY = 7_600_000
KIB_OF_SWAP = 3_800_000
FILES_EVERY = 0.25   # seconds
GPU_EVERY = 0.01
GPU_BUSY, GPU_IDLE = b"0x80000000\n", b"0x00000000\n"

# Name, processes, share of the load, and MB of memory for each process.
PROGRAMS = (
    ("systemd", 1, 0.01, 9), ("claude", 2, 0.34, 310), ("node", 3, 0.26, 160), ("chrome", 9, 0.16, 95), ("Xvnc", 1, 0.07, 70),
    ("tint2", 1, 0.01, 18), ("openbox", 1, 0.01, 12), ("smbd", 2, 0.03, 11), ("ps4-panel", 1, 0.01, 14), ("kworker/3:1-events", 1, 0.02, 0),
    ("systemd-journal", 1, 0.02, 21), ("avahi-daemon", 2, 0.01, 3), ("a (strange) name", 1, 0.05, 40),
)


def wave(t, *periods):
    """A smooth line between 0 and 1 that does not look the same twice."""
    return sum(math.sin(2 * math.pi * t / period + period) for period in periods) / (2 * len(periods)) + 0.5


class Console:
    """What an invented console has done since it started. step() moves it on."""

    def __init__(self, root, gpu=True, hot=False):
        self.root, self.hot = pathlib.Path(root), hot
        self.uptime = 2 * 86400 + 5 * 3600.0
        self.cores = [[40_000, 300_000] for _ in range(CORES)]   # busy and idle ticks
        self.traffic = {"down": 9e8, "up": 2e8, "read": 4e9, "write": 3e9}
        self.processes = [(name, share / count, memory) for name, count, share, memory in PROGRAMS for _ in range(count)]
        self.ticks = [500.0] * len(self.processes)
        self.register = None
        self.fixed_files()
        if gpu:
            self.graphics()

    def fixed_files(self):
        for path, text in {
            "proc/self/mountinfo": "28 1 254:0 / / rw,relatime shared:1 - ext4 /dev/mapper/linux rw\n",
            "sys/class/hwmon/hwmon0/name": "k10temp\n", "sys/class/hwmon/hwmon1/name": "ps4_fan\n", "sys/class/hwmon/hwmon1/temp1_crit": "75000\n",
            "sys/class/leds/ps4:white:status/brightness": "0\n", "var/lib/ps4-server/light": "off\n", "var/lib/ps4-server/fan": "normal\n",
            "run/ps4-server/root-disk": "internal\n",
        }.items():
            write(self.root / path, text)
        for core in range(CORES):
            write(self.root / f"sys/devices/system/cpu/cpu{core}/cpufreq/scaling_cur_freq", "1594000\n")
        (self.root / "sys/class/net/eth0/device").mkdir(parents=True)

    def graphics(self):
        device = self.root / "sys/class/drm/renderD128/device"
        write(device / "mem_info_vram_total", f"{1 << 30}\n")
        (device / "driver").symlink_to("../../../../bus/pci/drivers/amdgpu")
        node = self.root / "dev/dri/renderD128"
        node.parent.mkdir(parents=True)
        self.register = os.open(node, os.O_RDWR | os.O_CREAT)
        os.pwrite(self.register, GPU_IDLE, 0)

    def put(self, path, text):
        """Complete or not at all, as the kernel does: the panel can be reading it."""
        path = self.root / path
        write(path.with_name(path.name + ".new"), text).replace(path)

    def load(self):
        return 0.08 + 0.75 * wave(self.uptime, 47, 113, 19) ** 2

    def flicker(self):
        if self.register is not None:
            busy = random.random() < 0.05 + 0.6 * wave(self.uptime, 61, 23) ** 2
            os.pwrite(self.register, GPU_BUSY if busy else GPU_IDLE, 0)

    def step(self, seconds):
        self.uptime += seconds
        t, load = self.uptime, self.load()
        self.write_processor(seconds, load)
        self.put("proc/uptime", f"{t:.2f} {t * CORES / 2:.2f}\n")
        free, swapped = 0.62 - 0.2 * wave(t, 211, 71), 0.1 + 0.05 * wave(t, 300)
        self.put("proc/meminfo", f"MemTotal: {KIB_OF_MEMORY} kB\nMemAvailable: {int(KIB_OF_MEMORY * free)} kB\n"
                                 f"SwapTotal: {KIB_OF_SWAP} kB\nSwapFree: {int(KIB_OF_SWAP * (1 - swapped))} kB\n")
        self.put("sys/class/hwmon/hwmon0/temp1_input", f"{int(1000 * ((76 if self.hot else 57) + 12 * wave(t, 97, 173)))}\n")
        if self.register is not None:
            self.put("sys/class/drm/renderD128/device/mem_info_vram_used", f"{int((1 << 30) * (0.25 + 0.2 * wave(t, 83)))}\n")
        self.write_traffic(seconds)
        self.write_processes(seconds * TICKS * CORES * load)

    def write_processor(self, seconds, load):
        for number, core in enumerate(self.cores):
            busy = min(1, max(0, load * (0.6 + 0.8 * wave(self.uptime, 11 + 3 * number, 29 + number))))
            core[0] += busy * seconds * TICKS
            core[1] += (1 - busy) * seconds * TICKS
        whole = [sum(values) for values in zip(*self.cores)]
        self.put("proc/stat", "".join(f"cpu{name} {int(busy)} 0 0 {int(idle)} 0 0 0 0 0 0\n" for name, (busy, idle) in
                                      [(" ", whole), *enumerate(self.cores)]) + "ctxt 1\n")

    def write_traffic(self, seconds):
        for name, most, periods in (("down", 6e6, (31, 53)), ("up", 1.5e6, (43, 17)), ("read", 3e7, (37, 71)), ("write", 1.2e7, (13, 59))):
            self.traffic[name] += seconds * most * wave(self.uptime, *periods) ** 5
        for name, file in (("down", "rx_bytes"), ("up", "tx_bytes")):
            self.put(f"sys/class/net/eth0/statistics/{file}", f"{int(self.traffic[name])}\n")
        self.put("sys/dev/block/254:0/stat", f"1 0 {int(self.traffic['read'] / SECTOR)} 0 1 0 {int(self.traffic['write'] / SECTOR)} 0 0 0 0\n")

    def write_processes(self, ticks):
        for index, (name, share, memory) in enumerate(self.processes):
            self.ticks[index] += share * ticks * (0.5 + wave(self.uptime, 17 + index, 41))
            pages = memory * 1_000_000 // os.sysconf("SC_PAGE_SIZE")
            number = index + 1
            self.put(f"proc/{number}/stat", f"{number} ({name}) S 1 1 1 0 -1 0 0 0 0 0 {int(self.ticks[index])} 0 0 0 20 0 1 0 {number * 100} 0 0\n")
            self.put(f"proc/{number}/statm", f"{pages * 3} {pages + 900} 900 0 0 0 0\n")


def build(folder):
    subprocess.run(["go", "build", "-o", folder / "ps4-panel", "."], cwd=REPO / "server/panel", check=True)
    return folder / "ps4-panel"


def main():
    parser = argparse.ArgumentParser(description="The panel with an invented console.")
    parser.add_argument("--port", type=int, default=8099)
    parser.add_argument("--without-gpu", action="store_true")
    parser.add_argument("--hot", action="store_true", help="hot enough for the page to say so")
    options = parser.parse_args()
    signal.signal(signal.SIGTERM, lambda *_: sys.exit())   # so that the panel ends too
    with tempfile.TemporaryDirectory() as folder:
        folder = pathlib.Path(folder)
        console = Console(folder / "root", not options.without_gpu, options.hot)
        console.step(FILES_EVERY)
        code = write(folder / "code", CODE, 0o600)
        panel = subprocess.Popen([build(folder), "-listen", f"127.0.0.1:{options.port}", "-root", folder / "root", "-key-file", code,
                                  "-request-file", folder / "request", "-temporary-code-file", folder / "temporary"])
        print(f"http://localhost:{options.port}/stats   The code: {CODE}", flush=True)
        last = time.monotonic()
        try:
            while panel.poll() is None:
                time.sleep(GPU_EVERY)
                console.flicker()
                if (now := time.monotonic()) - last >= FILES_EVERY:
                    console.step(now - last)
                    last = now
        except KeyboardInterrupt:
            pass
        finally:
            panel.terminate()
            panel.wait()


if __name__ == "__main__":
    main()
