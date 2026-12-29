# Linux on the console's own disk

My console runs Linux from its internal disk, without a USB drive. **The code that does it is not here.** This page tells how it is made and what can go wrong, so that you can judge the idea and not only the result.

If you want Linux inside your console today, the [community guide](https://dionkill.github.io/ps4-linux-tutorial/internal-installation) has a method. It is not mine. Read its warnings, and copy your saved games first.

## The rule

Linux never writes to the PlayStation's file system. It only writes to the blocks of one file, which the PlayStation itself made.

The reason is a simulation. A power cut while Linux had the PlayStation's file system open for writing left it with wrong accounts of its space, and marked as clean. Nobody would notice until later.

## How it is done

1. **The PlayStation makes the file.** The console, running its own system, makes a file of about 350 GB and decides where it goes, as with any other file. Linux reserves nothing.
2. **Every sector of the file has its own number written in it.** So it is possible to know if a block is the one that it should be. With an empty file, a wrong map would look the same as a good one.
3. **Linux makes a map.** It opens the PlayStation's file system read-only, asks which blocks belong to the file, and makes a device that covers those blocks and no others.
4. **It compares before it writes.** It reads the numbers through the map. If one does not match, it stops, and Linux has written nothing.
5. **Only then, it installs.** Ubuntu goes inside that device, and the copy is compared.
6. **At every start** it makes the map again and compares it with the one that was approved. Until they match, the kernel is not allowed to write. Then it closes the PlayStation's file system and locks the whole disk and its partitions. Linux can only write through its map.

The partition is encrypted by the console. The key belongs to each console and comes from it at start-up. There is no key here, and no code or instructions to open that partition.

## What can go wrong

- **It has been done once.** One console, one southbridge, one disk, one firmware.
- **The first real write goes through the map.** If the map is wrong and the comparison does not see it, that write lands on the games.
- **The comparison is shorter than it was.** It was going to read every sector. In the end it reads the beginning and the end of each piece of the file, because inside a piece the map is a straight line. That should be enough. It is still less than reading everything.
- **The power cuts were simulated** by killing a virtual machine. That does not lose what a real disk keeps in its own memory. I had one real power cut, while the file was still being made, and the PlayStation lost the last 200 MB of it. I have not tried one with Linux inside.
- **The PlayStation can delete the file.** The guide warns that the storage check of the PS4 "might nuke" a `linux.img`. I have not tested what it does with mine.
- **The start is slower.** Making the map took about a minute and a half on my hard disk.
- **The space is gone for games**, and the PlayStation will not tell you why.
- **Removing it** means deleting that file with the console in PlayStation. I have not done it with Linux already inside.

## Why it is not published

A mistake here erases someone else's games, and I have one console to know if it works. What I would want to see first:

- three consoles with different southbridges;
- a copy of the saved games of each;
- a real power cut on each one, while it writes;
- a month of use.

It is also the part that opens a disk that the manufacturer encrypted. If it is ever published, it will be in a repository of its own.

## What this repository does about that disk

It depends on where Linux is. If it is on a USB drive, or inside a map like mine, the [disk guard](how-it-works.md#the-disk-guard) makes the whole disk read-only. If a part of it has to stay writable, the guard tells you which. With the guide's internal method, that is the case. Linux is in a file inside the PlayStation's file system, so that file system, already decrypted, stays open for writing. A mistake there can still damage the games.
