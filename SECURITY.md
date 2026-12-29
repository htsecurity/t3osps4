# Security

This is version 0.1 of a hobby project for a home network. It gives coding agents a machine of their own, on top of a jailbroken console. Do not put it on the open internet, do not open a port of your router to it, and do not keep on it anything that you cannot lose or that others must not read.

## Not fixed yet

A review of this code found these. None is fixed in this version.

**Panel**

1. **A ten-minute code gives a session of one year.** Only the code ends. Whoever enters with it has the same access as you.
2. **That session can read the code of the house.** The page has a button for it, and the same code opens the shared folder. So a ten-minute code can become a permanent one. A stolen cookie can do the same.
3. **You cannot end one session.** The cookie is derived from the code of the house, and it is the same for every device. The only way out is a new code for everybody ([how](#changing-the-code-of-the-house)).
4. **Anybody on your network can keep you from logging in.** After eight wrong codes in a row, the panel takes one more every ten seconds, and the limit is the same for everyone. Devices that are already in are not affected.
5. **The cookie also travels to the other services of the console.** Browsers do not separate cookies by port, so T3 Code or Jellyfin on the same address receive it too. Orders to the panel also need the exact `Origin` of its page, which stops another web page, but not a program that has the cookie.

**Agents**

6. **With this part, an agent in a sandbox can leave it.** The service that makes the screens starts programs outside the sandbox of the session that asks, and its socket is in `/tmp`, where a sandboxed Codex can reach it.
7. **Codex can use the desktop tools without asking you**: open programs and web pages, type, and move the mouse, on its own screen. The installer writes that into `~/.codex/config.toml`. Claude Code gets the same tools without that permission.
8. **The screens have no X11 key of their own.** Another account of the same Linux may be able to open them without a password.
9. **If Tailscale is installed and your user can manage it, each agent screen is shared with your whole tailnet** as soon as it opens, behind a VNC password of eight characters. There is no setting to turn it off yet.

**Tuning**

10. **`tuning/measure.sh` works as root in a folder that belongs to your user.** A program of that user could take advantage of it while it measures. Do not measure while agents are working.

If any of these is too much for you, install only `guard`, or wait.

## What comes open, and why

- **The panel is not encrypted.** It is plain http on port 80. Anybody who can listen to your network can read the code, the cookie and everything else.
- **The code of the house is on the TV**, as text and as a QR code. Whoever sees the screen, or a photograph of it, can enter. Do not publish photos of it.
- **Your user can read the code of the house**, because the TV menu works as that user. So can the agents. Their guide tells them not to; nothing stops them.
- **The agents work as your user.** They can read its files, its SSH keys and its sessions, and they can use `sudo` if it asks for no password. Their guide has rules (do not restart, do not write to other disks, do not show secrets). Rules in a text file are not a barrier.
- **Browsers need user namespaces for their own sandbox, and Ubuntu closes them.** The agents' part opens them for every program (`/etc/sysctl.d/90-ps4-agents.conf`). That gives an attacker inside the console more of the kernel to try.
- **Claude Code and Codex update themselves each hour**, with npm, as root, to the latest version. Google Chrome comes from Google and adds Google's own package list. No version is fixed. If one of those packages were bad one day, the console would have it within the hour. To stop the updates: `sudo systemctl disable --now t3os-update-agents.timer`.
- **T3 Code has its own rules.** With T3 Connect on, it also listens on your network, on port 3773, behind its own pairing. Whoever controls your T3 account can control the agents of this console. [Its documentation](https://github.com/pingdotgg/t3code/blob/main/docs/user/remote-access.md).
- **The kernel that I use has the processor's mitigations off** (Spectre and similar): `CONFIG_CPU_MITIGATIONS` is not set in [its configuration](https://gitlab.com/rmuxnet/linux/-/blob/ps4/7.3.4/config). It does not come from here.

## What the disk guard is, and what it is not

It asks the kernel to refuse writes to every disk that does not hold this Linux. It is there so that a wrong command, yours or an agent's, fails instead of erasing the PlayStation's disk.

- It does not stop root. Whoever has `sudo` can clear the flag with one command.
- If it cannot tell which disk holds the running system, it locks nothing and says so.
- If Linux is in a file or a partition of the console's own disk, a part of that disk may have to stay writable. It says which. A mistake there can still damage the disk.
- It has been tested with invented disks. Its tests against a real kernel exist (`make test-kernel`) and nobody has run them yet.

`sudo ps4-disk-guard plan` says what it does with your disks. How it decides: [docs/how-it-works.md](docs/how-it-works.md#the-disk-guard).

## What the panel does well

- It runs without privileges, as a user that systemd makes for it, and it cannot run commands. It leaves one word in a file, and a small program of root does it only if the word is on its list.
- Codes are compared in constant time, and have twelve characters.
- Orders that change something need the exact origin of the page. The panel answers only to the console's address or name, which stops DNS rebinding.
- It loads nothing from other sites.
- It does not log the address of the page, which can have the code from the QR. After entering, the browser goes to an address without it.

## Changing the code of the house

Every device leaves the panel, and the shared folder gets the new code too:

```bash
sudo rm /var/lib/ps4-server/house-code
sudo systemctl restart ps4-house-code
sudo systemctl restart ps4-panel
```

The TV shows the new one. An agent that knew the old one can no longer use it, but it can still read the new one: see above.

## Reporting a problem

Use **Report a vulnerability** in the Security tab of the repository, not a public issue. If the problem is in t3os, T3 Code, the kernel or the loader, tell its own project, unless it only happens because of what is here.

Never send your code, a photo of the TV with the QR, or anything from `/sys/firmware/ps4`.
