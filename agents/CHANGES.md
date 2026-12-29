# What comes from t3os, and what is different here

These files are parts of [t3os](https://github.com/pingdotgg/t3os) 0.0.8 (commit `d40d76f`), copyright T3 Tools Inc., under the MIT licence in [LICENSE](LICENSE). This project is unofficial, and T3 Tools has nothing to do with it. It uses parts of t3os on Ubuntu; it is not t3os.

t3os's installer, firewall and watchdogs are not used: they restart the machine, and on this console a restart goes back to PlayStation. Its logo and its picture are not here either.

These are different. In t3os they are under `stick/root/`, and here under `files/`:

| File | What is different |
|---|---|
| `usr/local/lib/t3os/desktop_mcp.py` | How a person can watch a screen without Tailscale: an SSH command with the user and the key of `/etc/ps4-server/config`. It asks Tailscale only with `PS4_SHARE_SCREENS=yes`. Its programs get the X11 key (`XAUTHORITY`). `screen_info` no longer says that the screen can be watched from t3os's main screen |
| `usr/local/bin/t3os-space` | Each screen has a random X11 key, given to Xvnc with `-auth` and to its programs with `XAUTHORITY`. Tailscale is not called unless `PS4_SHARE_SCREENS=yes`; if it is turned off later, the screens come out of the tailnet. Two new orders: `key` and `unshare` |
| `usr/local/lib/t3os/agent-shell.sh` | Sets and forgets `XAUTHORITY` together with `DISPLAY` |
| `etc/systemd/user/t3os-display.service`, `t3os-wm.service`, `t3os-panel.service` | The main screen has an X11 key too, new at each start. They are turned on only for the user of the console, not for every account |
| `usr/local/lib/t3os/panel` | A plain background with the name of the machine, instead of t3os's picture |
| `usr/local/bin/t3os-update-agents` | Installs with npm for the whole system, runs as root, downloads the new version before the old one goes, and leaves nothing in root's home |
| `etc/systemd/system/t3os-update-agents.service`, `.timer` | They were in `etc/systemd/user/`. Now they belong to the system, so there is no `sudo` inside |
| `etc/systemd/user/t3os-space-.slice.d/90-limit.conf` | 3 GB for each screen instead of 6 |
| `etc/xdg/t3os/tint2rc`, `openbox-menu.xml` | The menu is called Menu, in the same font as the rest |
| `etc/claude-code/managed-settings.json` | Without the notice of t3os's own updates |
| `etc/sysctl.d/90-ps4-agents.conf` | Four values of t3os's `90-t3os.conf`. The ones that restart the machine after an error are out. `vm.max_map_count` is out too: nothing in this part asks for more than Ubuntu's own value |

Every other file under `files/` is the same as in t3os.

These three are next to `files/`. They are adapted from t3os in part, and the rest of each one was written for this project:

| File | From | What is different |
|---|---|---|
| `AGENTS.md.in` | `etc/t3os/AGENTS.md` | The paragraphs about the screens, the browser, work after the session and text that is not instructions are t3os's, some of them word for word. New: what this console is, never restart it, never write to other disks, its codes, how slow it is, and the X11 key |
| `codex_settings.py` | `usr/local/sbin/t3os-desktop-setup` | What `managed` prints is t3os's, with another first line. New: adding the desktop tools to somebody's settings and taking them away. t3os approves all of those tools; here only the four that look: `screen_info`, `screenshot`, `windows` and `wait` |
| `part.sh` | `usr/local/sbin/t3os-desktop-setup` | The changes to the settings of Openbox are t3os's, and so is the way to install Chrome. New: the rest, with the question before the installation |

The font is IBM Plex Sans Condensed, under the SIL Open Font License 1.1. Its text is next to the font.
