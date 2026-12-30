#!/bin/bash
# Adds a phone panel, coding agents and speed settings to a PS4 that ALREADY runs Ubuntu 26.04.
# It does not jailbreak the console, does not start Linux on it, and writes nothing to the console's
# own disk outside this Linux. Unofficial: no relation with Sony or with T3 Tools.
#
#   ./install.sh plan [PART...]             every file, package and service that it would touch. Changes nothing
#   sudo ./install.sh install PART...       does what the plan says. It can be repeated
#   sudo ./install.sh remove PART...        takes it away, and puts back what was there before
#
#   guard    every disk that does not hold this Linux becomes read-only, except removable USB sticks
#   panel    light, fan, state, statistics and off button from the phone; TV menu; shared folder
#   agents   private screens for Claude Code and Codex, and their guide. It needs "guard", and brings it
#   tuning   memory and priority settings, measured on one console
#
#   --config FILE   settings other than the file "config". They are explained in config.example
#   --force-test    go on although this is not a PS4 with Ubuntu 26.04
#   --root DIR      only with --force-test: put the files in DIR, and show the orders instead of running them
#
# How to read it: this file has the order of things. lib/files.sh copies the files and takes them back,
# lib/config.sh checks the settings, and what each part does is in its own part.sh.
#
# What has been tested: all four parts were installed, used and removed on an Ubuntu 26.04 virtual machine
# with an ARM processor (docs/compatibility.md). The fan guard of "panel" came later, and has only run in the
# tests. The panel, the light and fan, the agents' screens and the speed settings come from a private
# installation that runs on one console; here they were renamed, translated and given an installer, and that
# new version has not run on a console yet.
set -euo pipefail
umask 022
export LC_ALL=C.UTF-8
HERE=$(cd "$(dirname "$0")" && pwd)
ROOT='' CONFIG_FILE='' FORCE='' ORDER='' ASKED=''
PARTS="guard panel agents tuning"

stop() { echo "install.sh: $*" >&2; exit 1; }
usage() { sed -n '/^#   \.\/install/,/^#   --root/s/^# \{0,1\}//p' "$HERE/install.sh" >&2; exit 2; }

# Every order that changes the system goes through here. With --root they are only shown.
run() { if [ -n "$ROOT" ]; then echo "   not run: $*"; else "$@"; fi; }
# Every question about the system, too. With --root nobody answers.
ask() { [ -n "$ROOT" ] || "$@" 2>/dev/null; }
as_user() { runuser -u "$PS4_USER" -- env HOME="$USER_HOME" USER="$PS4_USER" XDG_RUNTIME_DIR="/run/user/$USER_ID" PATH="$USER_HOME/.local/bin:/usr/local/bin:/usr/bin:/bin" "$@"; }

# A PS4 is always amd64. The other one is for trying this with --force-test on a virtual machine.
processor() { case "$(uname -s) $(uname -m)" in "Linux aarch64") echo arm64 ;; *) echo amd64 ;; esac; }

while [ $# -gt 0 ]; do
  case $1 in
    --config) [ $# -gt 1 ] || usage; CONFIG_FILE=$2; shift ;;
    --root) [ $# -gt 1 ] || usage; ROOT=${2%/}; shift ;;
    --force-test) FORCE=yes ;;
    plan | install | remove) [ -z "$ORDER" ] || usage; ORDER=$1 ;;
    guard | panel | agents | tuning) [ -n "$ORDER" ] || usage; ASKED="$ASKED $1" ;;
    *) usage ;;
  esac
  shift
done
[ -n "$ORDER" ] || usage
if [ "$ORDER" = plan ]; then ASKED=${ASKED:-$PARTS}; elif [ -z "$ASKED" ]; then usage; fi
if [ -n "$ROOT" ]; then
  [ -n "$FORCE" ] || stop "--root is for tests, and needs --force-test."
  [ -d "$ROOT" ] || stop "the folder $ROOT does not exist."
  case $ROOT in /*) ;; *) stop "--root needs a full path." ;; esac
fi

# shellcheck source=lib/config.sh
. "$HERE/lib/config.sh"
# shellcheck source=lib/files.sh
. "$HERE/lib/files.sh"
# shellcheck source=disk-guard/part.sh
. "$HERE/disk-guard/part.sh"
# shellcheck source=server/part.sh
. "$HERE/server/part.sh"
# shellcheck source=agents/part.sh
. "$HERE/agents/part.sh"
# shellcheck source=tuning/part.sh
. "$HERE/tuning/part.sh"

# Why this is not the machine that this was made for, or nothing if it is.
why_not_here() {
  local file release=$ROOT/etc/os-release
  [ "$(uname -s)" = Linux ] || { echo "this is not Linux"; return; }
  [ "$(uname -m)" = x86_64 ] || { echo "this processor is not the one of a PS4"; return; }
  [ -d "$ROOT/run/systemd/system" ] || { echo "systemd is not running"; return; }
  if ! grep -qx 'ID=ubuntu' "$release" || ! grep -qx 'VERSION_ID="26.04"' "$release"; then echo "this is not Ubuntu 26.04"; return; fi
  # Things that only the Linux kernels for the PS4 have: the start-up program's folder, the light, or Sony's own chips.
  for file in "$ROOT"/sys/firmware/ps4 "$ROOT"/sys/class/leds/ps4:*; do [ ! -e "$file" ] || return 0; done
  for file in "$ROOT"/sys/bus/pci/devices/*; do
    case "$(cat "$file/vendor" "$file/device" 2>/dev/null | tr '\n' ' ')" in "0x104d 0x90"*) return 0 ;; esac
  done
  echo "this computer does not look like a PS4"
}

missing_packages() {   # PACKAGE...
  local package
  for package in "$@"; do
    # shellcheck disable=SC2016 # dpkg-query fills this in
    [ "$(ask dpkg-query -W -f '${db:Status-Status}' "$package")" = installed ] || printf '%s ' "$package"
  done
}
install_packages() {
  local missing half=("$ROOT"/var/lib/dpkg/updates/[0-9]*)
  export DEBIAN_FRONTEND=noninteractive NEEDRESTART_MODE=l
  if [ -e "${half[0]}" ]; then   # Ubuntu installs nothing else until this is done
    echo "   Finishing the packages of Ubuntu that a cut left half installed"
    run dpkg --configure -a
  fi
  missing=$(missing_packages "$@")
  [ -n "$missing" ] || return 0
  echo "   Packages from Ubuntu: $missing"
  run apt-get update -q
  # shellcheck disable=SC2086 # one word for each package
  run apt-get install -y -q --no-install-recommends -o DPkg::Lock::Timeout=600 $missing
}

find_user() {
  USER_ID=$(id -u "$PS4_USER" 2>/dev/null) || USER_ID=''
  USER_HOME=$(getent passwd "$PS4_USER" 2>/dev/null | cut -d : -f 6) || USER_HOME=''
  [ -z "$USER_ID" ] || [ -n "$USER_HOME" ] || USER_HOME=/home/$PS4_USER
  if [ -z "$USER_ID" ]; then
    [ "$ORDER" = plan ] || [ -n "$ROOT" ] || stop "there is no user called $PS4_USER. Create it, or put yours in PS4_USER (see config.example)."
    USER_ID=1000 USER_HOME=/home/$PS4_USER
  fi
  USER_GROUP=$(id -gn "$PS4_USER" 2>/dev/null) || USER_GROUP=$PS4_USER
  [ "$USER_ID" != 0 ] || stop "PS4_USER cannot be root."
}

plan() {
  local why part mode source path packages mark list
  echo "Settings: from $SETTINGS_FROM, for the user $PS4_USER"
  echo "Any part also writes them to /etc/ps4-server/config, and keeps notes and copies in /var/lib/ps4-server."
  why=$(why_not_here)
  [ -z "$why" ] || echo "Careful: $why. To install here anyway you would have to add --force-test."
  for part in $ASKED; do
    echo; echo "== $part: $("${part}_about")"
    list=$("${part}_files")
    [ -z "$list" ] || echo "   Files (+ new, ~ replaces one, which is kept and comes back with \"remove\", = already installed):"
    while read -r mode source path; do
      [ -n "$mode" ] || continue
      mark='+'
      if [ -n "$(recorded "$part" "$path")" ]; then mark='='; elif exists "$ROOT$path"; then mark='~'; fi
      case $source in make:*) source="made by ${source#make:} in its part.sh" ;; *) source="from $source" ;; esac
      echo "     $mark $path   ($mode, $source)"
    done <<<"$list"
    # shellcheck disable=SC2046 # one word for each package
    packages=$(missing_packages $("${part}_packages"))
    echo "   Packages from Ubuntu that are missing: ${packages:-none}"
    "${part}_notes" | sed 's/^/   - /'
  done
  echo; echo "Nothing has been changed."
}

with_what_it_needs() {   # the agents never go without the guard, and it goes first
  local part out=' '
  for part in $PARTS; do
    case " $ASKED " in *" $part "*) out="$out$part " ;; *) [ "$part" != guard ] || case " $ASKED " in *" agents "*) out="$out$part " ;; esac ;; esac
  done
  ASKED=$out
}

install_parts() {
  local part
  with_what_it_needs
  for part in $ASKED; do "${part}_check"; done   # all of them, before anything changes
  mkdir -p "$ROOT/etc/ps4-server" "$STATE"
  settings_text >"$WORK/config" && install -m 644 "$WORK/config" "$ROOT/etc/ps4-server/config"
  for part in $ASKED; do
    echo "== $part"
    "${part}_before"   # it notes how things are, so it goes before the packages
    # shellcheck disable=SC2046 # one word for each package
    install_packages $("${part}_packages")
    "${part}_files" >"$WORK/list"
    place_files "$part" <"$WORK/list" || stop "a file of $part could not be put in its place. It can be repeated."
    "${part}_start"
    echo "   Done"
  done
}

# A new kernel of Ubuntu makes its start-up files with copies of what is in /etc then. After a removal those copies would
# still set the old values at every start. A PS4 does not have these files: Linux comes from the console's own loader.
old_start_up_files() {
  local image copy
  for image in "$ROOT"/boot/initrd.img-*; do
    [ -e "$image" ] || continue
    for copy in $(lsinitrd "$image" 2>/dev/null | grep -oE ' etc/(sysctl\.d|tmpfiles\.d|udev/rules\.d)/([0-9]+-)?ps4-[^ ]+'); do
      [ ! -e "$ROOT/$copy" ] || continue   # of a part that is still installed
      echo "The start-up files in /boot have copies of some settings that you have removed. To take them out: sudo update-initramfs -u -k all"
      return
    done
  done
}

remove_parts() {
  local part
  for part in $ASKED; do is_installed "$part" || stop "$part is not installed."; done
  case " $ASKED " in *" guard "*) case " $ASKED " in *" agents "*) ;; *) ! is_installed agents || stop "the agents need the guard. Remove them too: remove agents guard" ;; esac ;; esac
  for part in tuning agents panel guard; do   # the guard is the last to go
    case " $ASKED " in *" $part "*) ;; *) continue ;; esac
    echo "== $part"
    "${part}_stop" || echo "   (something of it was not running)"   # half an installation can be removed too
    take_back_files "$part" || stop "a file of $part could not be taken away. It can be repeated."
    "${part}_after"
    echo "   Removed. The packages of Ubuntu stay."
  done
  old_start_up_files
  find "$STATE" -type f -name '*.new' -delete   # of a power cut
  find "$STATE" -depth -type d -empty -delete
  for part in $PARTS; do ! is_installed "$part" || return 0; done
  rm -f "$ROOT/etc/ps4-server/config"
  rmdir "$ROOT/etc/ps4-server" 2>/dev/null || true
}

load_settings "$CONFIG_FILE"
find_user
WORK=$(mktemp -d)
trap 'rm -rf "$WORK"' EXIT
if [ "$ORDER" = plan ]; then plan; exit; fi

[ -n "$ROOT" ] || [ "$(id -u)" = 0 ] || stop "this needs sudo: sudo ./install.sh $ORDER$ASKED"
if [ "$ORDER" = remove ]; then remove_parts; exit; fi   # taking things away is never refused
why=$(why_not_here)
if [ -n "$why" ]; then
  [ -n "$FORCE" ] || stop "$why. Nothing has been changed."
  echo "Careful: $why. Going on because of --force-test."
fi
install_parts
