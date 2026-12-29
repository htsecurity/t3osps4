# Speed settings, and what they did on one console

These are measurements of **one** PS4, with Ubuntu 26.04 inside its internal hard disk, made on 29 December 2026. They are not a promise for yours: with an SSD, another disk or less memory in use, they may gain nothing. Measure before and after, and undo what does not help.

```
sudo ./measure.sh before      # about five minutes, without using the console meanwhile
sudo ./tune.sh                # or: sudo ../install.sh install tuning
sudo ./measure.sh after
./measure.sh compare          # less than 5 % counts as the same
sudo ./tune.sh --undo         # one step alone: sudo ./tune.sh --undo memory
```

| Test | Before | After |
|---|---|---|
| Open Blender while something is copied to the disk | 56 to 82 s (4 runs) | 47 to 52 s (4 runs) |
| Open Chrome for the first time (one run) | 31.2 s | 27.5 s |
| Answer of T3 Code with every core busy (one run) | 14 ms | 9 ms |
| Compressed memory | 3.7 GB | 7.4 GB |
| Processor, copy in memory, long read, small files | the same | the same |

The processor was already at its highest speed (1593 of 1600 MHz with the eight cores busy). The settings take away waiting; they do not add computing power. Two of the rows are a single run, so take them as a hint.

| Step | What it does |
|---|---|
| `writes` | At most 256 MB wait to be written, so a large copy freezes other programs for less time |
| `memory` | Compressed memory as large as the real one, up to 8 GB, and a program is closed instead of freezing everything. It needs `zram0`, which `systemd-zram-generator` creates |
| `priorities` | The TV and the user's services, such as T3 Code, go before the services of the system. Updates go last |

Tried and left out: the BFQ disk queue. With the other settings on, four runs of each gave the same (47 to 52 s without it, 49 to 51 s with it).

The scripts here were renamed and translated from the ones that made these measurements. In this form they have not run on a console. On an Ubuntu 26.04 virtual machine they applied their values, kept them after a restart and put the old ones back; that says nothing about speed.
