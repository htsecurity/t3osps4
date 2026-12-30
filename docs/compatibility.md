# Compatibility

Checked on 29 December 2026.

## What it has been tested on

One console. The first column is my private installation, which this repository comes from. The version that you are reading has not run on any.

| | My console | This version |
|---|---|---|
| Firmware | 12.00 | not run |
| Model | Not a Pro. I have not noted its CUH number | not run |
| Southbridge | Belize | not run |
| Disk | 1 TB hard disk, with Linux in a file inside | not run |
| Kernel | [7.3.4, "Server"](https://gitlab.com/rmuxnet/linux/-/releases/v7.3.4) | not run |
| Loader | the "512 MB" one from WebKitty | not run |
| GoldHEN | 2.4b19.3 | not run |
| System | Ubuntu 26.04 | Ubuntu 26.04 on a virtual machine, see below |
| T3 Code | 0.1.18 with T3 Connect | not included |
| Agents | Claude Code in use. Codex installed, without an account | not run |

What I have seen work there: the light off, the fan targets, the panel from the phone, going back to PlayStation, the agents' screens, and T3 Code from outside the house.

## On a virtual machine

On 29 December 2026 this version was installed, used and removed, with restarts in between, on an Ubuntu 26.04 virtual machine, with Ubuntu's own kernel, 7.0. **Its processor was ARM and not the PS4's x86-64.** So the panel was built for ARM, and Chrome, Claude Code and Codex were the ARM ones.

The statistics page came later. It was tried the same night on another machine like that one, with only `guard` and `panel`.

The fan guard came after both. This version of it has only run in the tests, with an invented console: neither on a virtual machine nor on a PS4.

| Part | What was seen there |
|---|---|
| `guard` | With Linux on a disk of its own, and with Linux in a file inside partition 27 of an encrypted disk, through a map, as in my console: the orders that erase disks failed, and Linux went on writing and starting. Also with Linux in a file as a loop device: the partition that holds it stays writable, and the guard says `partial`. In both, that partition was ext4, not the PlayStation's own format. With swap in use on a locked disk, a disk connected later was locked and the swap was turned off |
| `panel` | Getting in with both codes, logging out, wrong codes, orders without the key, the shared folder, the name on the network, restart the services and turn off. The statistics page: closed without a session, and with one, its processor, memory, swap, network, disk and programs agreed with `top`, `free`, `df`, `/proc/net/dev`, `/proc/diskstats` and `fio`. A jump of the clock did not break its five minutes; restarting the service empties them. That machine has no graphics chip and no temperature sensor, and the page said `Not available` for both. The permission for the graphics was tried with an invented graphics file: it opens only for reading, and the disks stay closed |
| `agents` | The programs, two screens at once, and typing in Chrome. The tools were called by hand, because no agent was signed in |
| `tuning` | The values applied, kept after a restart, and back to the old ones after removing it. Not whether they make anything faster |
| Removing all of it | The files, services, settings of the kernel and time zone of before came back. What stayed is what the installer says that stays: Ubuntu's packages, Chrome, Claude Code, Codex, the shared folder and your projects |

**Not tried anywhere in this form**: the graphics and the temperature of the statistics page, the light, the fan, the fan guard, going back to PlayStation, the check that this is a PS4, a screen with graphics, T3 Code, an agent that works with its account, a real Tailscale, and everything on x86-64, except installing, opening and removing the panel, which GitHub's machines do.

## What mine is made of

These are the public pieces under my installation. This is a list, not a recipe: the [guide](https://dionkill.github.io/ps4-linux-tutorial/distrodiy) explains how to bring a system of your own, and says that it is for advanced users.

| Piece | Which one |
|---|---|
| System | [Ubuntu Base](https://cdimage.ubuntu.com/ubuntu-base/releases/26.04/release/) 26.04.1, for amd64: Ubuntu without a kernel or a desktop |
| Kernel | [7.3.4, "Server"](https://gitlab.com/rmuxnet/linux/-/releases/v7.3.4), by rmuxnet |
| Start-up program | [Thebe](https://gitlab.com/gaycorp/thebe-initramfs). Mine is modified for the internal disk, and that version is not here |
| Loader | the "512 MB" one that [WebKitty](https://github.com/ArabPixel/WebKitty) offers |

With Linux on a USB drive, nothing of [my internal disk](internal-disk.md) is needed.

## What the installer asks for

- Ubuntu 26.04 on an x86-64 processor, with systemd.
- Something that only a PS4 kernel has: the folder `/sys/firmware/ps4`, a light called `ps4:*`, or Sony's own chips.
- For the light and the fan, a kernel with those drivers. Without them the rest of the panel works, and it says that they cannot be read.

Other distributions are refused, because the names of the packages, services and files are Ubuntu 26.04's, and I have tried no other. `--force-test` goes on anyway, and then you are the test.

## Firmware

The console needs a jailbreak at every start of Linux, so the firmware decides. These lists change every few days. Look at them, not at this page:

| Source | What it says on 29 December 2026 |
|---|---|
| [Guide by DionKill](https://dionkill.github.io/ps4-linux-tutorial/information) | 5.05 to 14.02 |
| [Linux loader](https://github.com/ArabPixel/ps4-linux-loader) | Ticks 5.05 and 7.00 to 14.05. Lists 6.00 to 6.72 without a tick |
| [WebKitty](https://github.com/ArabPixel/WebKitty) | Ways in up to 14.02, and one for 14.04. The row for 14.05 is empty |

**Do not update the console.** You cannot go back. If you are going to buy one, ask for the version first: Settings, System, System Information.

## Models

The guide says that every console that can run a homebrew enabler can run Linux, and that the three southbridges (Aeolia, Belize and Baikal) work since kernel 7.3. That is what the guide says; I have tried one.

Known limits, from the [guide](https://dionkill.github.io/ps4-linux-tutorial/issues) and the [kernel](https://gitlab.com/rmuxnet/linux):

- No suspend and no hibernation, on any model.
- The graphics chip stays at its top speed when idle.
- On the Pro, some drawing errors remain.
- On consoles with the Aeolia southbridge, the network cable can keep one core busy.

## Power

Sony's own figures, in watts, with HD output. **They were measured with the PlayStation's system, not with Linux.** [Source](https://www.playstation.com/en-gb/legal/ecodesign/).

| Model | Home menu | Streaming video | Playing, average of three games |
|---|---|---|---|
| Fat CUH-1016A | 83.7 | 92.8 | 137.3 |
| Fat CUH-11xx | 77.6 | 81.9 | 115.1 |
| Fat CUH-12xx | 65.9 | 67.5 | 95.1 |
| Slim CUH-20xx | 48.5 | 52.5 | 82.8 |
| Slim CUH-21xx | 41.8 | 47.0 | 75.2 |
| Slim CUH-22xx | 40.0 | 46.9 | 78.2 |
| Pro CUH-70xx | 60.4 | 59.3 | 126.1 |
| Pro CUH-71xx | 58.5 | 57.4 | 139.0 |
| Pro CUH-72xx | 53.9 | 54.7 | 146.4 |

The three games are not the same for every model, so do not compare the last column.

What nobody has measured, as far as I have found: a PS4 with Linux, idle or working. I have not measured mine either, and the console has no sensor for it. It takes a meter in the wall socket. If you have one, that number is worth more than this table.

## Telling me about yours

Open an issue with the model (CUH number, on the label underneath), southbridge, firmware, kernel (`uname -r`), where Linux is (USB, internal disk), and what `./install.sh plan` says. Before you paste it, remove the names of your disks if you have set `PS4_WRITABLE_DISKS`: they include the serial number. No photos of the TV with the QR.
