"""tune.sh on invented /sys, /proc and /etc folders, and the table of measure.sh."""
import os
import pathlib
import subprocess
import tempfile
import unittest

from tests.helpers import REPO, fake_command, load, missing, prepared, write

GB = 1024 * 1024 * 1024
table = load("tuning/table.py", "ps4_table")


class Tuning(unittest.TestCase):
    program_file = "tuning/tune.sh"

    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.temporary = pathlib.Path(temporary.name)
        self.root = self.temporary / "root"
        user = subprocess.run(["id", "-un"], capture_output=True, text=True, check=True).stdout.strip()
        self.user_id = os.getuid()
        for path, text in {
            "etc/ps4-server/config": f"PS4_USER='{user}'\n", "run/x": "", "usr/lib/systemd/system/smbd.service": "",
            "proc/sys/vm/dirty_bytes": "0\n", "proc/sys/vm/dirty_ratio": "20\n", "proc/sys/vm/dirty_background_bytes": "0\n",
            "proc/sys/vm/dirty_background_ratio": "10\n", "proc/sys/vm/swappiness": "100\n", "proc/swaps": "Filename Type Size Used Priority\n",
            "proc/meminfo": "MemTotal: 7700000 kB\nMemAvailable: 5000000 kB\n", "sys/kernel/mm/lru_gen/min_ttl_ms": "0\n",
            "sys/block/zram0/disksize": f"{4 * GB}\n", "sys/fs/cgroup/cgroup.controllers": "cpuset cpu io memory pids\n",
        }.items():
            write(self.root / path, text)
        self.bin = self.temporary / "bin"
        self.bin.mkdir()
        if missing("flock"):
            fake_command(self.bin, "flock", ":")
        if missing("getent"):
            fake_command(self.bin, "getent", 'echo "$2:x:1000:1000::/home/$2:/bin/sh"')
        self.program = prepared(self.program_file, self.root, self.temporary, [('HERE=$(cd "$(dirname "$0")" && pwd)', f"HERE={REPO}/tuning")])
        self.before = self.tree()

    def tree(self):
        return {str(p.relative_to(self.root)): p.read_text() for p in self.root.rglob("*") if p.is_file() and p.name != "ps4-tuning.lock"}

    def tune(self, *words):
        done = subprocess.run([self.program, *words], capture_output=True, text=True, env={**os.environ, "PATH": f"{self.bin}:{os.environ['PATH']}"})
        self.assertEqual(done.stderr, "")
        return done.returncode, done.stdout


class TuneTest(Tuning):
    def test_everything_is_applied_and_undone_exactly(self):
        code, out = self.tune()
        self.assertEqual(code, 0, out)
        after = self.tree()
        self.assertEqual(after["proc/sys/vm/dirty_bytes"], "268435456\n")
        self.assertEqual(after["proc/sys/vm/swappiness"], "180\n")
        self.assertEqual(after["sys/kernel/mm/lru_gen/min_ttl_ms"], "1000\n")
        self.assertIn("zram-size = min(ram, 8192)", after["etc/systemd/zram-generator.conf.d/50-ps4-tuning.conf"])
        self.assertIn(f"etc/systemd/system/user-{self.user_id}.slice.d/50-ps4-tuning.conf", after)
        self.assertIn(f"etc/systemd/system/user@{self.user_id}.service.d/50-ps4-tuning.conf", after)
        self.assertIn("etc/systemd/system/smbd.service.d/50-ps4-tuning.conf", after)
        self.assertNotIn("etc/systemd/system/t3os-update-agents.service.d/50-ps4-tuning.conf", after)
        self.assertIn("t3os-update-agents.service is not installed yet", out)
        code, out = self.tune("--undo")
        self.assertEqual(code, 0, out)
        # 0 bytes cannot be written back: the percentage was in charge, and it goes back to its own value.
        changed = {path for path, text in self.tree().items() if self.before.get(path) != text}
        self.assertEqual(changed, {"proc/sys/vm/dirty_bytes", "proc/sys/vm/dirty_background_bytes"})
        self.assertEqual(self.tree()["proc/sys/vm/dirty_ratio"], "20\n")
        self.assertFalse((self.root / "etc/sysctl.d").exists())
        self.assertFalse((self.root / "var/lib/ps4-tuning").exists())

    def test_repeating_it_does_not_forget_how_things_were(self):
        self.tune("memory")
        self.tune("memory")
        self.assertEqual(self.tune("--undo", "memory")[0], 0)
        self.assertEqual(self.tree()["proc/sys/vm/swappiness"], "100\n")

    def test_one_step_leaves_the_others_alone(self):
        self.tune("writes")
        self.assertEqual({p for p in self.tree() if p.startswith("etc/")} - set(self.before), {"etc/sysctl.d/95-ps4-writes.conf"})
        self.assertIn("It was not applied", self.tune("--undo", "memory")[1])

    def test_what_this_linux_does_not_have_is_left_out(self):
        for path in ("proc/sys/vm/dirty_bytes", "sys/kernel/mm/lru_gen/min_ttl_ms", "sys/block/zram0/disksize", "sys/fs/cgroup/cgroup.controllers"):
            (self.root / path).unlink()
        (self.root / "sys/block/zram0").rmdir()
        code, out = self.tune()
        self.assertEqual(code, 0, out)
        self.assertEqual(out.count("Left out"), 4)
        self.assertEqual({p for p in self.tree() if p.startswith("etc/")} - set(self.before), {"etc/sysctl.d/95-ps4-writes.conf"})
        self.assertNotIn("dirty_bytes", self.tree()["etc/sysctl.d/95-ps4-writes.conf"])

    def test_the_compressed_memory_waits_while_it_is_full(self):
        write(self.root / "proc/swaps", "Filename Type Size Used Priority\n/dev/zram0 partition 4194300 3000000 100\n")
        code, out = self.tune("memory")
        self.assertEqual(code, 0, out)
        self.assertIn("Large programs are open", out)

    def test_wrong_steps_change_nothing(self):
        code, out = self.tune("everything")
        self.assertEqual(code, 2)
        self.assertIn("writes memory priorities", out)
        self.assertEqual(self.tree(), self.before)


class TableTest(unittest.TestCase):
    def lines(self, *results):
        rows = [{"name": name, "label": label, "value": value, "unit": unit, "better": better} for name, label, value, unit, better in results]
        with tempfile.TemporaryDirectory() as folder:
            path = pathlib.Path(folder) / "results"
            path.write_text("\n".join(map(table.json.dumps, rows)) + '\n{"name": "cut')
            labels = list(dict.fromkeys(row["label"] for row in rows))
            return table.table(table.read(path), labels).splitlines()

    def test_the_middle_run_counts_and_the_sign_depends_on_what_is_better(self):
        lines = self.lines(*[("Open", "before", v, "s", "less") for v in (90, 60, 70)], ("Open", "after", 49, "s", "less"),
                           ("Read", "before", 100, "MB/s", "more"), ("Read", "after", 80, "MB/s", "more"),
                           ("Same", "before", 100, "MB/s", "more"), ("Same", "after", 104, "MB/s", "more"),
                           ("Mode", "before", "performance", "", ""), ("Mode", "after", "powersave", "", ""))
        self.assertRegex(lines[0], r"^Test +before +after +Difference$")
        self.assertRegex(lines[2], r"^Open +70 s +49 s +-30 %  better$")
        self.assertRegex(lines[3], r"^Read +100 MB/s +80 MB/s +-20 %  worse$")
        self.assertRegex(lines[4], r"\+4 %  same$")
        self.assertRegex(lines[5], r"changed$")

    def test_what_was_not_measured_is_said(self):
        lines = self.lines(("Open", "before", 1.5, "s", "less"), ("Open", "after", None, "", ""), ("Chrome", "before", None, "", ""))
        self.assertRegex(lines[2], r"^Open +1.5 s +not measured$")
        self.assertEqual(len(lines), 3)


class MeasureTest(Tuning):
    """The test that runs nothing, and where the others write. What they measure needs the console."""
    program_file = "tuning/measure.sh"

    def test_the_state_is_saved_and_shown(self):
        write(self.root / "sys/class/hwmon/hwmon1/temp1_input", "61500\n")
        code, out = self.tune("before", "state")
        self.assertEqual(code, 0, out)
        results = table.read(self.root / "var/lib/ps4-measures/results.jsonl")
        self.assertEqual(results["Compressed memory"]["values"], {"before": ["4096 MB"]})
        self.assertEqual(results["Most data waiting to be written"]["values"], {"before": ["20 % of memory"]})
        self.assertIn(results["Temperature"]["values"]["before"], ([61], [62]))
        self.assertIn("Compressed memory", self.tune("compare")[1])
        self.assertEqual(self.tune("Before!")[0], 2)
        self.assertEqual(self.tune("before", "nothing")[0], 2)

    def test_root_never_writes_in_a_folder_of_the_user(self):
        seen = self.temporary / "seen"
        for name in ("sleep", "blender"):
            fake_command(self.bin, name, ":")
        fake_command(self.bin, "df", "echo 50G")
        fake_command(self.bin, "timeout", 'shift; exec "$@"')
        fake_command(self.bin, "runuser", 'shift 3; exec "$@"')
        fake_command(self.bin, "dd", f'for word; do case $word in of=*) echo "root ${{word#of=}}" >>"{seen}"; : >"${{word#of=}}" ;; esac; done')
        fake_command(self.bin, "google-chrome-stable", f'for word; do case $word in --user-data-dir=*) folder=${{word#*=}} ;; esac; done\n'
                     f'mkdir -p "$folder"; echo "user $folder" >>"{seen}"; ls -ld "$folder/.." "$folder/../.." | cut -c 1-10 >>"{seen}"\nexit 1')   # no times: the sum of them needs a newer bash than the one of a Mac
        self.assertEqual(self.tune("before", "open", "chrome")[0], 0)
        lines = seen.read_text().splitlines()
        load_file, profile = lines[0].removeprefix("root "), lines[1].removeprefix("user ")
        work = os.path.dirname(load_file)
        self.assertRegex(work, r"/var/tmp/ps4-measure\.\w+$")
        self.assertEqual(profile, f"{work}/user/chrome")
        self.assertEqual(lines[2:4], ["drwx------", "drwx--x--x"])   # the user's folder, and the one of root around it
        self.assertFalse(os.path.exists(work))


if __name__ == "__main__":
    unittest.main()
