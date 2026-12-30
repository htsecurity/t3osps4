<p align="center">
  <img src="docs/images/cover-en.jpg" width="100%" alt="A black PS4 on a wooden desk at night, with its light bar on. A paper label on it says @ps4, and a tiny worker with a yellow hard hat sits on its edge and waves. The words: Don't throw it out. Give it a second life.">
</p>

<h1 align="center">t3osps4</h1>

<p align="center">
  Your old PS4, as a small home server for coding agents.<br>
  T3 Code and Claude Code run on the console, and you use them from your phone.
</p>

<p align="center">
  <a href="https://github.com/htsecurity/t3osps4/actions/workflows/ci.yml"><img src="https://github.com/htsecurity/t3osps4/actions/workflows/ci.yml/badge.svg?branch=main" alt="Result of the checks"></a>
</p>

<p align="center">
  <b>English</b> · <a href="README.es.md">Español</a> · <a href="#install">Install</a> · <a href="#how-it-works">How it works</a> · <a href="#what-does-not-work-well">What does not work well</a> · <a href="SECURITY.md">Security</a>
</p>

**Unofficial.** Not affiliated with, endorsed by or maintained by T3 Tools or Sony. It uses parts of [t3os](https://github.com/pingdotgg/t3os) on Ubuntu. It is not t3os. Problems with this go here, not to T3 Tools.

> [!IMPORTANT]
> **You need a PS4 that already boots Ubuntu 26.04.** This repository does not jailbreak the console and does not start Linux on it.
>
> It is version 0.1. It comes from what I run on my own PS4, but [this cleaned-up copy has not run on one yet](#what-is-real).

<table>
  <tr>
    <td width="33%"><img src="docs/images/alive.webp" width="100%" alt="An old PS4 under thick dust, with RIP written in it with a finger. A gust takes the dust away, the light turns on and a label that says @ps4 lands on it."></td>
    <td width="33%"><img src="docs/images/agents.webp" width="100%" alt="Four tiny rooms inside the chip of the console. Little workers with yellow helmets type on their laptops; one drinks coffee and another sleeps on the desk."></td>
    <td width="33%"><img src="docs/images/light.webp" width="100%" alt="The light of the PS4 goes from blue to white, orange and purple, and then off."></td>
  </tr>
  <tr>
    <td align="center"><b>It wakes up</b></td>
    <td align="center"><b>It codes</b></td>
    <td align="center"><b>Lights off</b></td>
  </tr>
</table>

<p align="center">
  You turn its light off from the phone, and the agents keep working.<br>
  <sub>From my film about it. These are 3D animations, not photos of my console.</sub>
</p>

## How it works

<p align="center">
  <img src="docs/images/how-en.svg" width="760" alt="You write from the phone or the computer, with T3 Code. T3 Connect takes it to the PS4, at home or away. There, T3 Code passes it to Claude Code, which uses AI models in the cloud with your account. The PS4 also has the panel, which opens only on the home network, a private screen for each agent and a shared folder. Those three are in this repository; T3 Code and Claude Code are not.">
</p>

You write to an agent from your phone or your computer, at home or away. The agent works on the PS4, on a screen of its own. The AI model that it uses is in the cloud, with your own account.

## The panel

<p align="center">
  <img src="docs/images/panel-en.png" width="100%" alt="Three phones with the panel: the first page, the live statistics with the charts of the processor, the graphics and the temperature, and the controls of the light and the fan.">
</p>

<p align="center"><sub>The real pages, with an invented console behind them. To see them on a computer with Go and Python 3, without a PS4: <code>make example</code>.</sub></p>

## What you get

| Part | What it does |
|---|---|
| `guard` | Makes every disk that does not hold this Linux read-only, except removable USB sticks, so that a wrong `dd` or `mkfs` fails. It stops accidents, not root. If Linux is in a file on the PlayStation's own disk (the guide's internal method), the games' partition stays writable. Tried on the disks of a virtual machine, not on a PS4's |
| `panel` | A web page for the phone: light off or in four colours, fan, disk space, memory, temperature, restart the services, turn off, back to PlayStation. A second page has live statistics: processor, graphics, temperature, memory, network, disk and programs. Also a menu with a QR code on the TV, and a shared folder. If memory runs out or the chip overheats, a guard sets the fan to its maximum; it [does not stop a hang](docs/how-it-works.md#the-panel). English and Spanish |
| `agents` | From t3os: a private screen for each agent session, and tools to use it. Also Google Chrome, Claude Code and Codex; the last two update themselves each hour |
| `tuning` | Memory and priority settings, with [what they did on my console](tuning/README.md). They may gain nothing on yours |

Each part can be installed and removed on its own, except that `agents` always brings `guard`.

## Before you start

1. **A PS4 that can be jailbroken.** The [community guide](https://dionkill.github.io/ps4-linux-tutorial/) covers firmware 5.05 to 14.02. 14.04 and 14.05 got public jailbreaks in December 2026; the one for 14.05 was only days old when I wrote this, on the 29th. [Check the list](docs/compatibility.md#firmware) before you buy, and do not update the console.
2. **Linux on it, and it has to be Ubuntu 26.04.** The guide covers the kernel, the start-up and other distributions. It has no Ubuntu ready to use, and its page about [bringing your own](https://dionkill.github.io/ps4-linux-tutorial/distrodiy) says that it is for advanced users. This is the hard part, and it is not solved here. The public pieces that I used: [what mine is made of](docs/compatibility.md#what-mine-is-made-of).
3. **A keyboard**, a network, and an account on that Ubuntu with `sudo`.
4. **An account or a subscription for the agent**, such as Claude Code. It is not in the prices below.

Copy your saved games somewhere else first.

## Install

On the console:

```bash
git clone https://github.com/htsecurity/t3osps4
cd t3osps4
cp config.example config        # your user, language, keyboard. Optional if your user is called ps4
./install.sh plan               # every file, package and service. Changes nothing
sudo ./install.sh install guard panel
sudo ps4-code                   # a code and a link. Use it within ten minutes; that phone then stays in for up to 12 hours
```

If Linux is in a file on a disk, `plan` needs `sudo` too: only root can see which disk that file is on.

The `agents` part installs Claude Code, Codex and Google Chrome, and gives each agent a screen of its own. **With it, an agent that works in a sandbox can leave it**, so the installer asks for a "yes" first. Read [SECURITY.md](SECURITY.md) and then:

```bash
sudo ./install.sh install agents
```

Without that part, install [Claude Code](https://code.claude.com/docs/en/overview) yourself: T3 Code needs an agent. Then, in both cases:

1. Sign in to the agent on the console: run `claude` and follow what it says.
2. Install T3 Code, which does not come with this: [its instructions](https://github.com/pingdotgg/t3code/blob/main/docs/user/install.md).
3. Link it with [T3 Connect](https://github.com/pingdotgg/t3code/blob/main/docs/user/remote-access.md), to use it from the phone.

To undo a part: `sudo ./install.sh remove panel`. The files that were there before come back. Ubuntu's packages, Chrome, Claude Code, Codex and your own files stay. If Ubuntu had copied a setting into its start-up files, the installer tells you the command that takes it out.

The installer refuses to install on anything that is not a PS4 with Ubuntu 26.04, unless you add `--force-test`.

## What is real

- On my console, one PS4: Ubuntu 26.04, T3 Code 0.1.18 and Claude Code, linked once and then used from the phone, at home and away. The light bar goes off from the phone. I looked at it, and it is off.
- The agents run on the PS4. The AI models do not: they run in the cloud, with your own account.
- The panel, the agents' screens and the speed settings come from that setup, cleaned, renamed and translated. The installer and the disk guard are new. **None of it has run on a PS4 in this form yet.** All four parts were installed, used and removed, with restarts in between, on an Ubuntu 26.04 virtual machine. It had an ARM processor, so the programs for the PS4's own processor have not run there. The fan guard of `panel` came later, and this version of it has only run in the tests, with an invented console. [What was tried](docs/compatibility.md#on-a-virtual-machine).
- The statistics page comes from my console too. There it is a separate program in Python; here it was written again in Go, inside the panel. **This version has not run on a PS4.** It has run on the virtual machine, which has no graphics chip and no temperature sensor, so those two have only been tried with an invented console.
- The film is an animation of what my own console does. The statistics in it are a recording of my console, and one shot was rendered on it; the other screens are drawn. Photos get to the shared folder from the phone's Files app, not from the panel. The desktop, Blender with the PS4's graphics and Jellyfin, which plays the films, are not in this repository.
- It is version 0.1. One security problem [stays open on purpose](SECURITY.md#what-stays-open-on-purpose): with the `agents` part, an agent that works in a sandbox can leave it. That is why the installer asks before it installs that part.

<table>
  <tr>
    <td width="42%"><img src="docs/images/rendered.webp" width="100%" alt="A grey model of the console turns into the finished one, square by square: black, with its @ps4 label, on a round wooden base."></td>
    <td>
      <b>My PS4 drew this.</b><br><br>
      96 frames in 7 minutes with Blender, on its own graphics chip, without reaching 64 °C. Each frame is drawn whole: the squares are an effect of the scene.<br><br>
      It is one shot of the film. A Mac rendered the others. Blender and the graphics driver that it needs are not in this repository: <a href="THIRD_PARTY.md#on-my-console-but-not-here">what my console has</a>.
    </td>
  </tr>
</table>

## What does not work well

- **It does not start by itself.** After a power cut or a restart it is a PlayStation again. Someone has to open the console's browser and start Linux by hand, and sometimes the jailbreak needs several tries. It can stay on all day. It does not come back alone.
- **There is no sleep mode.** PS4 Linux cannot suspend. It is on or it is off.
- **It is slow.** Eight 2013 cores at 1.6 GHz, no AVX2, and 8 GB of memory shared with the graphics. On my console, with a hard disk and not an SSD, Chrome takes about half a minute to open the first time. Large builds are not for this machine.
- **It has one user: me.** One console, with Linux on its own disk since 29 December 2026. I have no long uptime to show you.
- **The panel is plain http.** It is for a home network, never for the open internet.

## Price and power

Cheap to buy, or free if you own one. Not cheap to run.

| | Price | Where and when |
|---|---|---|
| Used PS4, 500 GB, Spain | 108.95 € | [Cash Converters](https://www.cashconverters.es/es/es/comprar/videojuegos-y-consolas/ps4/consolas/), 29 December 2026, asking price |
| Used PS4, 500 GB, USA | $104.75 | [PriceCharting](https://web.archive.org/web/20261107030926/https://www.pricecharting.com/console/playstation-4), console alone, copy of 7 November 2026 |
| Raspberry Pi 5, 8 GB, new, board only | $175 | [PCWorld](https://pcworld.com/article/3275871/ouch-the-raspberry-pi-5-just-hit-an-eye-watering-385.html), 3 November 2026 |

To be fair to the Raspberry Pi: it needs no jailbreak, it starts by itself after a power cut, and it very likely uses much less electricity; I have not compared them.

[Sony measured](https://www.playstation.com/en-gb/legal/ecodesign/) between 40 and 84 W on the PlayStation's home menu, depending on the model. If Linux used the same, that would be 29 to 60 kWh a month. That sum is mine, and so is the "if": **I have not measured my console, and I have found no measurement of a PS4 under Linux.** It could be more, because [this kernel](https://gitlab.com/rmuxnet/linux) keeps the graphics chip at its top speed when idle. The table by model is in [compatibility](docs/compatibility.md#power).

## More

- [How it works](docs/how-it-works.md)
- [What it has been tested on](docs/compatibility.md)
- [Linux on the console's own disk](docs/internal-disk.md): how mine works, what can go wrong, and why that code is not here
- [Security](SECURITY.md)

## Thanks

This stands on other people's work: [t3os](https://github.com/pingdotgg/t3os) and [T3 Code](https://github.com/pingdotgg/t3code) by T3 Tools, the [guide](https://github.com/DionKill/ps4-linux-tutorial) by DionKill, the [kernel](https://gitlab.com/rmuxnet/linux) by rmuxnet and [everyone before](https://dionkill.github.io/ps4-linux-tutorial/ending), [Thebe](https://gitlab.com/gaycorp/thebe-initramfs), [WebKitty](https://github.com/ArabPixel/WebKitty) and [GoldHEN](https://github.com/GoldHEN/GoldHEN). What is copied here and what is only linked, with licences: [THIRD_PARTY.md](THIRD_PARTY.md).

The film is not in this repository. Its music is ["Funky Fusion (Instrumental)"](https://ccmixter.org/files/tobias_weber/58119) by Aussens@iter (Tobias Weber), [CC BY 3.0](https://creativecommons.org/licenses/by/3.0/), cut and fitted to the picture. Its voice is synthetic.

This project's own code is under the [MIT licence](LICENSE). Written with Claude Code.

Made by [htsecurity](https://github.com/htsecurity). You'll find my other apps at [htsecurity.github.io](https://htsecurity.github.io/en/).
