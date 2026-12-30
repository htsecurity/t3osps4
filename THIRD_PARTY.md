# Work of others

Checked on 29 December 2026. "Here" means that a copy is in this repository. Everything else is downloaded from its own place, by the installer or by you.

## Here

| What | Where | Licence | Whose |
|---|---|---|---|
| Parts of [t3os](https://github.com/pingdotgg/t3os) 0.0.8, commit `d40d76f` | `agents/` | MIT, [agents/LICENSE](agents/LICENSE) | Copyright (c) 2026 T3 Tools Inc. |
| IBM Plex Sans Condensed Medium, the file that t3os 0.0.8 has | `agents/files/usr/local/share/fonts/t3os/` | SIL Open Font License 1.1, [the text next to it](agents/files/usr/local/share/fonts/t3os/OFL-IBMPlexSansCondensed.txt) | Copyright © 2017 IBM Corp., reserved font name "Plex" |

What was changed in the t3os files, one by one: [agents/CHANGES.md](agents/CHANGES.md). The font is the same file as in t3os; its SHA-256 is `426350c298277f7f9d1a93956572799ca3d16e2d43e7f60eec8382bcd795ec30`.

The MIT licence covers the code, not the names. T3 Tools has a [trademark policy](https://github.com/pingdotgg/t3code/blob/main/TRADEMARK.md) for its names and logos. None of its logos is here, and neither is the picture of t3os.

The pictures in `docs/images/` were made for this project. The console in them is a 3D model built from its measurements, without logos. The only thing of others in them is the wood of the desk: [Walnut Veneer](https://polyhaven.com/a/walnut_veneer), from Poly Haven, CC0.

In `agents/`, the guide, the settings of Codex and the look of Openbox are adapted from t3os too; that list says which parts. The rest of this repository was written for this project, under the [MIT licence](LICENSE).

## Downloaded by the installer

| What | Part | From | Licence |
|---|---|---|---|
| Packages of Ubuntu: Samba, Avahi, TigerVNC, Openbox, tint2, Node.js, Go and others. The whole list: `./install.sh plan` | all | Ubuntu | Each its own, in `/usr/share/doc/PACKAGE/copyright` |
| [Google Chrome](https://www.google.com/chrome/), latest version | `agents` | `dl.google.com` | Proprietary, Google's terms |
| [Claude Code](https://code.claude.com/docs/en/overview), latest version | `agents` | npm, `@anthropic-ai/claude-code` | Proprietary, Anthropic's terms |
| [Codex](https://github.com/openai/codex), latest version | `agents` | npm, `@openai/codex` | Apache-2.0 |

These are not fixed to a version or checked against a hash of mine. Because of the proprietary ones, there is no ready-made image of my console, and there will not be one.

The configuration of Openbox is made on the console from the one in Ubuntu's package. The panel uses only Go's standard library, and is built on the console.

## Needed before, and only linked

| What | Licence | Note |
|---|---|---|
| [T3 Code](https://github.com/pingdotgg/t3code) | MIT, T3 Tools Inc. | I use 0.1.18 |
| [PS4 Linux guide](https://github.com/DionKill/ps4-linux-tutorial) | MIT | By DionKill |
| [Linux kernel for the PS4](https://gitlab.com/rmuxnet/linux) | GPL-2.0, as Linux | By rmuxnet, over the work of [many others](https://dionkill.github.io/ps4-linux-tutorial/ending). It carries firmware for the Wi-Fi with terms of its own, which I have not checked |
| [Thebe](https://gitlab.com/gaycorp/thebe-initramfs) | GPL-3.0 or later | The start-up program. Mine is modified so that it does not open the console's disk for writing. That version is not here |
| [WebKitty](https://github.com/ArabPixel/WebKitty) | AGPL-3.0 | The page that opens the console and starts Linux |
| [Linux loader](https://github.com/ArabPixel/ps4-linux-loader) | None declared for the whole; its kexec part is BSD, two clauses | For that reason it can only be linked |
| [GoldHEN](https://github.com/GoldHEN/GoldHEN) | None declared in its repository | Only linked |

## On my console, but not here

Ubuntu's graphics driver takes the PS4's chip for another one and hangs with heavy work. My console has [Mesa](https://archive.mesa3d.org/mesa-26.0.8.tar.xz) 26.0.8, built there from its source with:

- nine patches from [ps4-video-archlinux](https://github.com/DionKill/ps4-video-archlinux), commit `38eea9c4`. The files do not say who wrote each one. The repository has a copy of Mesa's licence next to them and declares none of its own;
- two fixes by Timur Kristóf, [sent to Mesa](https://gitlab.freedesktop.org/mesa/mesa/-/merge_requests/41583).

The panel, the agents and the disk guard do not need it.

## Sony and the rest

There is no code, firmware, key or image of Sony here. PlayStation and PS4 are trademarks of Sony Interactive Entertainment. Ubuntu is a trademark of Canonical. t3os, T3 Code and T3 Tools are names of T3 Tools. They are here only to say what this uses and works with, and so is the "t3os" inside the name of this project.
