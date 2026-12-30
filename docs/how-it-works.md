# How it works

Everything here goes on top of an Ubuntu 26.04 that is already running on the console. It is shell, Python and Go, in files that you can read before you install them.

```
phone ──T3 Connect──> T3 Code ──> Claude Code, Codex ──> private screens      agents/
phone ──http, port 80──> ps4-panel ──one word──> ps4-request ──> systemd       server/
                                                            └──> light, fan
other computers ──SMB──> shared folder                                         server/
every disk that does not hold this Linux, except USB sticks: read-only         disk-guard/
Ubuntu 26.04 and a kernel for the PS4                                          not here
```

"On my console" below means the private installation that the panel, the agents' screens and the speed settings come from. The installer and the disk guard are new. None of it has run on a console in this form yet; it has on [a virtual machine](compatibility.md#on-a-virtual-machine), except the fan guard, which came later and has only run in the tests.

## The installer

`install.sh` has four parts: `guard`, `panel`, `agents` and `tuning`. What each one does is in its own `part.sh`.

- `plan` lists every file, package and service, and what the guard would do with your disks. It changes nothing.
- A file that was already there is kept in `/var/lib/ps4-server/originals` and comes back when you remove the part. If you edited one of its files, your version is saved in `/var/lib/ps4-server/changed`.
- It can be repeated. If it stops half way, run it again or remove the part. If the power went while Ubuntu's packages were being installed, it finishes those first (`dpkg --configure -a`).
- Some settings also change the kernel that is running. The installer notes what they were, and removing the part puts them back at once, without a restart.
- Ubuntu copies some settings into its start-up files in `/boot` when it updates the kernel. After removing a part its copies would still act at each start, so the installer looks for the ones that belong to nothing installed, and tells you the command that takes them out. A PS4 starts Linux in another way, and may have none.
- The settings are in [config.example](../config.example). The file is read as a list, never run, and a value that does not fit is refused.

The speed settings keep their own notes, in `/var/lib/ps4-tuning`.

## The disk guard

`ps4-disk-guard` runs at every start, before anybody can log in, and each time that a disk appears. It follows the running system down to the disks that hold it, through partitions, encryption, block maps, loop files, RAID and btrfs. Then it asks the kernel to refuse writes to all the others.

| Where Linux is | What gets locked |
|---|---|
| A USB drive | The console's own disk, whole, and every other fixed disk |
| Inside the console's disk, through a map of blocks that covers only its own file (mine) | The whole disk and its partitions. Linux writes through the map, which was already open |
| A file inside the PlayStation's file system, as a loop device | Everything except what that file system is mounted from: it has to stay writable, and the guard says so |
| A disk that only has Linux, and is not a PlayStation's | Every other disk. This one stays writable whole, with its `/boot` and its swap |
| A partition of the console's disk | The other partitions, by their names. The disk as a whole has to stay writable, and the guard says so |
| It cannot tell | Nothing, and it says why |

USB sticks that say that they are removable stay writable. So do the disks that you name in `PS4_WRITABLE_DISKS`, but a disk of a PlayStation in that list stays locked, and the guard says so.

The guard leaves one word about how it ended: `locked`, `partial` or `unknown`. If it is not `locked`, or there is no word because the guard could not finish, the TV and `ps4-status` say it.

The lock is a flag in memory. Nothing is written to the disks, and it is gone when Linux closes. If a lock ever made Linux itself read-only, the guard opens that disk again.

The flag does not stop the kernel from writing to swap that is already on. So the guard also turns off any swap on the disks that it locks. The locks go first, because to empty a swap can take minutes. When a disk is connected it is udev that calls the guard, and udev does not let its programs stop swap or mounts, so a service does that part: `ps4-disk-guard-again`. The same service looks once more at each start, when the swap of `/etc/fstab` is on. If the swap does not fit in memory it stays on, and the word is `partial`. The installer refuses if `/etc/fstab` would mount one of them for writing or use its swap at the start.

The second row depends on something that the kernel does: a map that is already open keeps writing over a disk marked read-only. The start-up program of my console relies on it. I saw it on Ubuntu's kernel 7.0, on a virtual machine that started from a map like that: Linux wrote through it, and the rest of the disk did not change. `make test-kernel` checks it too. I have not seen it with this guard on the PS4's kernel.

## The panel

A web server written in Go, with no libraries from outside. Its page asks for the state every five seconds: disk space, memory, the hottest sensor, time on, light, fan, and whether the shared folder, T3 Code and Jellyfin answer. Jellyfin is not installed by this; the page shows a card for it only if you have it.

**It cannot do anything by itself.** To change something it leaves one word in a file, such as `light-off` or `poweroff`. systemd sees the file and starts `ps4-request`, as root, which knows eleven words and refuses the rest.

**Codes.** The console makes a code of twelve characters for the house. It opens the panel and the shared folder, and the TV shows it with a QR. `sudo ps4-code` makes another one that lasts ten minutes, to give in a chat, so that you can ask an agent for it without walking to the TV. It is tried on the panel before it is shown. Its end is counted in seconds since the start, because the clock of the console jumps when it gets network.

**Sessions.** Each device that enters gets a random session of its own. With the code of the house it lasts a year at most, and it survives a restart: the panel keeps the hash of each one in `/var/lib/private/ps4-panel`. With a ten-minute code it lasts 12 hours at most, it is only in memory, and it ends when the panel starts again. The page shows who is in, and can log out one or all. If a browser forgets the page's own key, it asks for the code again. More: [SECURITY.md](../SECURITY.md#who-can-get-into-the-panel).

**Light.** The kernel driver offers one file for each colour. To turn the light off, the program writes 255 and then 0 to the same colour; a 0 alone does nothing. The driver cannot say what the light shows, so the panel remembers what you chose. On my console the light goes off; I checked it by eye.

**Fan.** There is no speed to choose. The console has its own controller, and what you choose is the temperature that it tries to hold:

| Choice | Target |
|---|---|
| Normal | 75 °C, what the driver sets at every start |
| Cool | 68 °C |
| Maximum | 60 °C |

On my console, with the eight cores busy, Normal reached 70 °C and Maximum went down to 58 °C in a minute. When Linux closes, it goes back to 75.

**Fan guard.** `ps4-fan-guard` looks at the memory and the temperature every second. If memory runs out, the chip reaches 78 °C or Linux starts to stumble, it sets the target to 60 °C, and puts your choice back after five minutes of calm. It has to act before a hang: a frozen Linux can no longer change the target, but the console's controller goes on holding the last one. **It does not stop the hang, and it does not close any program.** The one hang that I have seen came from memory, with 26 simulated sessions of 400 MB each; the chip was at 72 to 75 °C before, so it was not the heat. The original has been running on my console since 30 December 2026: its 14 tests pass there, and it uses 13 MB of memory and 24 ms of processor each minute. I made a copy with a lower heat limit act there, but the target was already 60, so I did not see the fan change. **I have not provoked a real hang with the guard on.** The version here does the same, in English and with this repository's names, and two things changed: if one of the readings fails it goes on with the others, and without a driver for the fan it closes and is not started again. It has only run in the tests, not on a virtual machine or a PS4. While it acts, the page shows Maximum. If you choose another one in the middle of the danger, the page may say that the console has not changed it, but it is saved, and it comes back when all is calm. What it did: `journalctl -u ps4-fan-guard`.

**Statistics.** The page `/stats` shows the last five minutes. The panel measures every two seconds, also when nobody looks, so that the page opens with its charts full. It keeps them in memory only. Nothing there changes anything.

| What | Where it comes from |
|---|---|
| Processor, and each core | The time that `/proc/stat` counts as busy. Waiting for the disk is not busy |
| Graphics | See below |
| Temperature | The hottest sensor, as in the first page |
| Memory and swap | `/proc/meminfo` |
| Network | The bytes of the real connections, cable and Wi-Fi. Not the ones of containers, nor Tailscale's own, which travel inside |
| Disk | What is read and written on the disk that holds this Linux. If its file system is btrfs, or spreads over several disks, "Not available" |
| Programs | The name and the numbers of each process. Processes with the same name are added up. Only while somebody looks at the page, because it is what costs the most |

The kernel of the PS4 has no file that says how busy the graphics chip is. So the panel does what [radeontop](https://github.com/clbr/radeontop) does: it reads a register of the chip, `GRBM_STATUS`, 50 times each second, and counts how many times it says that it was working. That means time, not effort: a light job and a heavy one can both say 100 %. **It does not include the part of the chip that encodes and decodes video**, nor how fast the chip runs. "Kept for the graphics" is the memory reserved for the chip, and the chip can use more of the rest.

What cannot be read says "Not available", and its line breaks. For the graphics, `journalctl -u ps4-panel | grep graphics` says why. No gap is filled in. The times are counted since the panel started, because the clock of the console jumps when it gets network. **There are no watts**: the console has no sensor for that.

What it costs has not been measured on a PS4. On a Mac with an Apple processor, with an invented console of 26 processes, the panel used about 1 % of one core with nobody looking and a little more with the page open. On the virtual machine, with two cores of an Apple processor and no graphics chip to read, it used 0.12 % of one core with nobody looking, 0.44 % with the page open, and 8 MB of memory. A PS4 is much slower. To see it on yours: `systemctl show ps4-panel -p CPUUsageNSec`, twice, a minute apart.

`make example` opens the panel on any computer that has Go, with an invented console behind it.

**TV.** When your user signs in on the TV, it shows the QR, the address and a menu with one key for each thing: PlayStation, turn off, terminal, information, and Wi-Fi if the system has `nmtui`. After five minutes the screen goes almost black.

**Restart the services** means `systemctl soft-reboot`: programs restart and the kernel stays. A real restart would return the console to PlayStation.

## The agents

**With this part, an agent that works in a sandbox can leave it.** [Why](../SECURITY.md#what-stays-open-on-purpose).

Parts of t3os 0.0.8. The differences are listed one by one in [agents/CHANGES.md](../agents/CHANGES.md).

- A service gives each agent session a virtual screen of its own, with its own mouse and keyboard, so two agents do not get in each other's way. The screen waits for 30 minutes after the session ends. Each one can use up to 3 GB of memory. Only the user of the console gets them, not other accounts.
- The agents get tools to see that screen and use it. Codex may look without asking, and asks before it acts, unless its session has full access. Each screen has an X11 key of its own.
- You can watch it over SSH with a VNC viewer; the tool gives you the command.
- Claude Code, Codex and Google Chrome are installed for the whole system. The first two update themselves each hour.
- Both agents read [a guide](../agents/AGENTS.md.in) written for this machine: never restart it, never write to other disks, how slow it is.

The t3os installer is not used. It is made for a PC, and it installs watchdogs that restart the machine. Here a restart ends in PlayStation.

T3 Code is not included. It is what connects your phone with the agents, and it has its own installer.

## Speed settings

Three steps that you can undo one by one: less data waiting to be written, more compressed memory, and priorities. What they do and what I measured: [tuning/README.md](../tuning/README.md).

## Tests

`make test` runs what can run on any computer. It uses invented disks, folders and commands. `make lint` checks the code. `make test-kernel` tries the guard on a real Linux kernel, and that another account cannot open the screen of an agent; it needs root, and makes its own small disks and screen. The CI of the repository also installs and removes the panel on a machine that is thrown away. It has not run yet, because nothing was published before.
