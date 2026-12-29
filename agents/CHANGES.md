# What comes from t3os, and what is different here

These files are parts of [t3os](https://github.com/pingdotgg/t3os) 0.0.8 (commit `d40d76f`), copyright T3 Tools Inc., under the MIT licence in [LICENSE](LICENSE). This project is unofficial, and T3 Tools has nothing to do with it. It uses parts of t3os on Ubuntu; it is not t3os.

t3os's installer, firewall and watchdogs are not used: they restart the machine, and on this console a restart goes back to PlayStation. Its logo and its picture are not here either.

These are different. In t3os they are under `stick/root/`, and here under `files/`:

| File | What is different |
|---|---|
| `usr/local/lib/t3os/desktop_mcp.py` | How a person can watch a screen without Tailscale: an SSH command with the user and the key of `/etc/ps4-server/config` |
| `usr/local/lib/t3os/panel` | A plain background with the name of the machine, instead of t3os's picture |
| `usr/local/bin/t3os-update-agents` | Installs with npm for the whole system, runs as root, and downloads the new version before the old one goes |
| `etc/systemd/system/t3os-update-agents.service`, `.timer` | They were in `etc/systemd/user/`. Now they belong to the system, so there is no `sudo` inside |
| `etc/systemd/user/t3os-space-.slice.d/90-limit.conf` | 3 GB for each screen instead of 6 |
| `etc/xdg/t3os/tint2rc`, `openbox-menu.xml` | The menu is called Menu, in the same font as the rest |
| `etc/claude-code/managed-settings.json` | Without the notice of t3os's own updates |
| `etc/sysctl.d/90-ps4-agents.conf` | Four values of t3os's `90-t3os.conf`. The ones that restart the machine after an error are out |

Every other file under `files/` is the same as in t3os.

Written for this project: `AGENTS.md.in` (the guide that both agents read), `codex_settings.py` and `part.sh`.

The font is IBM Plex Sans Condensed, under the SIL Open Font License 1.1. Its text is next to the font.
