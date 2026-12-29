# Security

This is version 0.1 of a hobby project for a home network. It gives coding agents a machine of their own, on top of a jailbroken console. Do not put it on the open internet, do not open a port of your router to it, and do not keep on it anything that you cannot lose or that others must not read.

## What stays open on purpose

**With the `agents` part, an agent that works in a sandbox can leave it, and do anything that your user can do.** If your user uses `sudo` without a password, that is everything.

The service that makes the screens starts programs outside the sandbox of the session that asks, and its socket is in `/tmp`, where a sandboxed Codex with network access can reach it. I saw it on a virtual machine with Codex 0.180: with network access on in its sandbox, a command of its shell made a screen and wrote a file outside. With network access off, which is how it comes, the same command could not reach the socket. That is a setting of Codex and it can change, so do not count on it. t3os is made for a PC that only its owner uses, where this is a choice. Here strangers install it, so I count it as a problem. I did not find a good way to close it in this version: an agent that can use its screen can also open the terminal in the menu of that screen. So this part is never installed unless you ask for it, and the installer explains this and waits for a "yes".

If that is too much for you, install only `guard` and `panel`.

## Who can get into the panel

| Code | Where it comes from | What it gives |
|---|---|---|
| The code of the house | The TV | This device stays in for a year at most. The same code opens the shared folder |
| A ten-minute code | `sudo ps4-code` | It has to be used within ten minutes. That device then stays in for 12 hours at most, or until the panel starts again |

- **A guest can do almost everything that you can**: light, fan, restart the services, turn off. A guest cannot see the code of the house, and in the list of devices sees only their own.
- **A guest can see the statistics too**: how busy the console is and the names of the programs that use the most, such as `claude` or `chrome`. That says what you run and when. The page never reads the rest of a command, which can carry a key, nor paths, nor whose program it is. A program chooses its own name, so do not put a secret there. Nothing on that page changes anything. The option `hidepid` of `/proc` does not hide them from the panel, because systemd gives its service a `/proc` of its own. `ProtectProc=invisible` in the service does, and then the page says "Not available" there.
- **The panel never shows the code of the house.** It is on the TV, and nowhere on the page.
- **You can log out one device, or all of them**, in "Who is in". Each one has a random session of its own, and the console keeps only its hash. A new code for the house also ends all of them.
- **Wrong codes are limited for each address of the network**: eight in a row, and then one every ten seconds. Somebody who tries codes does not lock you out from your own phone. Behind it there is a much larger limit for everybody, so many addresses together could still do it for a while, even if one device takes them all.
- **An order needs more than the cookie.** Browsers do not separate cookies by port, so T3 Code or Jellyfin on the same address receive it too. For that reason an order also needs a second key, which the page keeps apart and sends in a header of its own, and the exact origin of the page.

## What the agents may do

- **Codex can look at its own screen without asking you**: a screenshot, the list of windows, and waiting. To open programs and web pages, to type or to use the mouse, it follows the approvals that you chose for that session. With full access it asks for nothing. If you answer "always" to one of those questions, Codex remembers it. Claude Code asks as it always does.
- **Each screen has an X11 key of its own**, new each time, in a file that only your user can read. Without it, another account of the same Linux cannot open the screen. Tried on a virtual machine, with real screens and a second account.
- **The screens are not shared with Tailscale** unless you put `PS4_SHARE_SCREENS=yes` in the settings. With it, every device in your tailnet can reach them, behind a VNC password of eight characters.

## What comes open, and why

- **The panel is not encrypted.** It is plain http on port 80, and only on IPv4. Anybody who can listen to your network can read the code, the cookie, the key for the orders and everything else, and then use them. None of the above helps against that. It is for a home network that you trust, and never for the open internet.
- **The code of the house is on the TV**, as text and as a QR code. Whoever sees the screen, or a photograph of it, can enter. Do not publish photos of it.
- **Your user can read the code of the house**, because the TV menu works as that user. So can the agents. Their guide tells them not to; nothing stops them.
- **The agents work as your user.** They can read its files, its SSH keys and its sessions, and they can use `sudo` if it asks for no password. Their guide has rules (do not restart, do not write to other disks, do not show secrets). Rules in a text file are not a barrier.
- **Browsers need user namespaces for their own sandbox, and Ubuntu closes them.** The agents' part opens them for every program (`/etc/sysctl.d/90-ps4-agents.conf`). That gives an attacker inside the console more of the kernel to try. Removing the part closes them again at once.
- **Claude Code and Codex update themselves each hour**, with npm, as root, to the latest version. Google Chrome comes from Google and adds Google's own package list. No version is fixed. If one of those packages were bad one day, the console would have it within the hour. To stop the updates: `sudo systemctl disable --now t3os-update-agents.timer`.
- **T3 Code has its own rules.** With T3 Connect on, it also listens on your network, on port 3773, behind its own pairing. Whoever controls your T3 account can control the agents of this console. [Its documentation](https://github.com/pingdotgg/t3code/blob/main/docs/user/remote-access.md).
- **The kernel that I use has the processor's mitigations off** (Spectre and similar): `CONFIG_CPU_MITIGATIONS` is not set in [its configuration](https://gitlab.com/rmuxnet/linux/-/blob/ps4/7.3.4/config). It does not come from here.

## What the disk guard is, and what it is not

It asks the kernel to refuse writes to every disk that does not hold this Linux, except removable USB sticks and the disks that you name in `PS4_WRITABLE_DISKS`. The console's own disk is refused in that list. It is there so that a wrong command, yours or an agent's, fails instead of erasing the PlayStation's disk.

- It does not stop root. Whoever has `sudo` can clear the flag with one command.
- If it cannot tell which disk holds the running system, it locks nothing and says so.
- If Linux is in a file or a partition of the console's own disk, a part of that disk may have to stay writable. It says which. With the guide's internal method, that part is the one with the games. A mistake there can still damage them.
- If it could not finish, the TV and `ps4-status` say so.
- The kernel goes on writing to swap that was already on when its disk was locked. So after locking, the guard turns that swap off: at every start, once the swap of `/etc/fstab` is on, and each time that it locks a disk that has just been connected. The installer also refuses a line of `/etc/fstab` that would turn it on. What stays open: somebody who runs `swapon` later, on a locked disk that already has a swap area, writes to it until one of those moments. And swap that does not fit in memory cannot be turned off: then the TV and `ps4-status` say that not everything is protected.
- It has been tried on an Ubuntu 26.04 virtual machine, with real start-ups: `dd`, `mkfs`, `wipefs`, partition editors and `mount` could not change a locked disk, whose contents were the same before and after. It has not been tried on a PS4, nor on its kernel. [What was tried](docs/compatibility.md#on-a-virtual-machine).

`sudo ps4-disk-guard plan` says what it does with your disks. How it decides: [docs/how-it-works.md](docs/how-it-works.md#the-disk-guard).

## What the panel does well

- It runs without privileges, as a user that systemd makes for it, and it cannot run commands. It leaves one word in a file, and a small program of root does it only if the word is on its list.
- **It can read the graphics chip, and nothing else in `/dev`.** The statistics page needs it to say how busy the chip is. Its user is in the group `render`, and systemd opens those files to it only for reading. With that a program could also give work to the chip; this one only reads one register. The permission is a file of its own, `/etc/systemd/system/ps4-panel.service.d/graphics.conf`. If you delete it and run `sudo systemctl daemon-reload` and `sudo systemctl restart ps4-panel`, the page says "Not available" there and the rest works. On a virtual machine, with an invented graphics file, it opened only for reading, and disks, memory and keyboards stayed closed. It has not been tried with the chip of a PS4.
- Codes are compared in constant time, and have twelve characters.
- The panel answers only to the console's address or name, which stops DNS rebinding.
- It loads nothing from other sites.
- The code of the QR arrives in the address of the page. It only fills in the form, no log gets it, and the page takes it out of the address at once.

## Changing the code of the house

Every device leaves the panel, and the shared folder gets the new code too:

```bash
sudo rm /var/lib/ps4-server/house-code
sudo systemctl restart ps4-house-code
sudo systemctl restart ps4-panel
```

The TV shows the new one. An agent that knew the old one can no longer use it, but it can still read the new one: see above.

## Reporting a problem

Use **Report a vulnerability** in the Security tab of the repository, not a public issue. Tell me first, also when it looks like a t3os problem. I will pass it on if it also happens with the official t3os on a PC.

Never send your code, a photo of the TV with the QR, or anything from `/sys/firmware/ps4`.
