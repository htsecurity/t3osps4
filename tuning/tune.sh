#!/bin/bash
# Applies the speed settings of files/. Runs as root on the console. It can be repeated.
# Every setting is a file of its own, and what was there before is noted in /var/lib/ps4-tuning, so --undo undoes exactly this.
#   tune.sh [--undo] [STEP...]     without steps, all of them: writes, memory, priorities
#   tune.sh --list                 the files that it can put, and changes nothing
# They were measured on one console with a hard disk (README.md). On another one they may gain nothing.
set -uo pipefail
umask 022
ROOT=   # the tests put a folder here
HERE=$(cd "$(dirname "$0")" && pwd)
# shellcheck source=server/files/usr/local/lib/ps4-server/common.sh
. "$HERE/../server/files/usr/local/lib/ps4-server/common.sh"
STATE=$ROOT/var/lib/ps4-tuning SYS=$ROOT/sys PROC=$ROOT/proc
STEPS=(writes memory priorities)
MINE=50-ps4-tuning.conf
ZRAM_CONF=/etc/systemd/zram-generator.conf.d/$MINE

skip() { echo "   Left out: $*"; }
as_user() { runuser -u "$PS4_USER" -- env XDG_RUNTIME_DIR="/run/user/$USER_ID" "$@"; }
note() { grep -qxF -- "$2" "$STATE/$step.$1" 2>/dev/null || echo "$2" >>"$STATE/$step.$1"; }
systemd_runs() { [ -d "$ROOT/run/systemd/system" ]; }

# put PATH [SOURCE]: copies one file of files/ to its place. The folders it creates are noted, the deepest first.
put() {
  local dir=${1%/*}
  while [ ! -d "$ROOT$dir" ]; do note folders "$dir"; dir=${dir%/*}; done
  note files "$1"
  mkdir -p "$ROOT${1%/*}" && install -m 644 "${2:-$HERE/files$1}" "$ROOT$1"
}
# live PATH VALUE BACK_VALUE [BACK_PATH]: changes a value of the running kernel. How to go back is noted only the first time.
live() {
  grep -q "^$1 " "$STATE/$step.values" 2>/dev/null || echo "$1 ${4:-$1} $3" >>"$STATE/$step.values"
  { echo "$2" >"$1"; } 2>/dev/null || { echo "   Linux does not accept $2 in $1"; return 1; }
}
# Installs a sysctl file with only the lines that this kernel knows, and applies them.
sysctl_file() {
  local file=/etc/sysctl.d/$1 key equals value path now back any='' code=0 new
  new=$(mktemp)
  while read -r key equals value; do
    [ "$equals" = = ] || { echo "$key $equals $value" >>"$new"; continue; }
    path=$PROC/sys/${key//.//}; back=$path
    [ -e "$path" ] || { skip "this Linux does not have $key"; continue; }
    now=$(cat "$path")
    # 0 bytes means that the percentage is in charge. The kernel does not accept that 0 back, but it does accept the percentage.
    [ "$now" != 0 ] || { back=${path/_bytes/_ratio}; now=$(cat "$back"); }
    live "$path" "$value" "$now" "$back" || { code=1; continue; }
    echo "$key = $value" >>"$new"; any=1
  done <"$HERE/files$file"
  [ -z "$any" ] || put "$file" "$new" || code=1
  rm -f "$new"; return $code
}
reload_units() {
  systemd_runs || { echo "   systemd is not running: this counts from the next start."; return 0; }
  systemctl daemon-reload || return
  [ ! -S "/run/user/$USER_ID/systemd/private" ] || as_user systemctl --user daemon-reload
}

zram_is_large() {   # already as large as files/ asks: all the memory, up to 8 GB
  local ram size
  ram=$(awk '/^MemTotal/{m = $2 / 1024; print int(m < 8192 ? m : 8192)}' "$PROC/meminfo")
  size=$(($(cat "$SYS/block/zram0/disksize" 2>/dev/null || echo 0) / 1048576))
  [ $((size + 50)) -ge "$ram" ]
}
# Seen on the console: systemd took the swap away but left the device with its old size, and then it could not start again.
empty_zram() {
  local try state=$SYS/block/zram0/initstate
  for try in 1 2 3 4 5 6 7 8 9 10; do
    [ "$(cat "$state" 2>/dev/null)" = 1 ] && ! grep -q zram0 "$PROC/swaps" || return 0
    udevadm settle -t 2 2>/dev/null
    { echo 1 >"$SYS/block/zram0/reset"; } 2>/dev/null || sleep 0.5
  done
  echo "   The compressed memory is still in use after $try attempts."
}
# The compressed memory can only change its size when it is empty, so what it holds must fit outside.
resize_zram() {
  local used free
  used=$(awk '/zram0/{print $4}' "$PROC/swaps"); free=$(awk '/^MemAvailable/{print $2}' "$PROC/meminfo")
  [ $((${used:-0} * 2)) -lt "$free" ] || { later=1; echo "   Large programs are open: the compressed memory changes its size at the next start. Or close them and repeat."; return 0; }
  systemd_runs || return 0
  systemctl daemon-reload && systemctl stop dev-zram0.swap systemd-zram-setup@zram0.service
  empty_zram
  systemctl reset-failed systemd-zram-setup@zram0.service dev-zram0.swap 2>/dev/null
  systemctl start dev-zram0.swap
  grep -q zram0 "$PROC/swaps" || { echo "   The compressed memory has not started again. Try: sudo systemctl start dev-zram0.swap"; return 1; }
}

writes() { sysctl_file 95-ps4-writes.conf; }   # shorter freezes during large copies

memory() {   # more compressed memory, and no freezes when it runs out
  local ttl=$SYS/kernel/mm/lru_gen/min_ttl_ms zram='' code=0
  if [ -e "$SYS/block/zram0" ]; then zram=1; else skip "there is no compressed memory (zram0). Ubuntu's package for it is systemd-zram-generator"; fi
  [ -z "$zram" ] || sysctl_file 95-ps4-memory.conf || code=1
  # Alone, a larger compressed memory could make a freeze longer.
  [ -e "$ttl" ] || { skip "this Linux does not have min_ttl_ms, and without it the compressed memory does not grow either"; return $code; }
  live "$ttl" 1000 "$(cat "$ttl")" && put /etc/tmpfiles.d/ps4-tuning.conf || return
  [ -n "$zram" ] || return $code
  put "$ZRAM_CONF" || return
  zram_is_large || resize_zram || code=1
  return $code
}

priorities() {   # the TV and T3 Code before Docker, the agents' jobs and the updates
  local has unit slice=$SYS/fs/cgroup/user.slice
  has=" $(cat "$SYS/fs/cgroup/cgroup.controllers" 2>/dev/null) "
  [[ $has == *" cpu "* && $has == *" memory "* ]] || { skip "this Linux does not share out processor and memory by groups"; return 0; }
  for unit in system/{user.slice,user-UID.slice,user@UID.service,session-.scope} user/app.slice; do
    put "/etc/systemd/${unit/UID/$USER_ID}.d/$MINE" "$HERE/files/etc/systemd/$unit.d/$MINE" || return
  done
  for unit in smbd.service t3os-update-agents.service; do
    if [ -e "$ROOT/etc/systemd/system/$unit" ] || [ -e "$ROOT/usr/lib/systemd/system/$unit" ]; then put "/etc/systemd/system/$unit.d/$MINE" || return
    else skip "$unit is not installed yet. Repeat this step when it is."; fi
  done
  reload_units || return
  systemd_runs || return 0
  [ "$(cat "$slice/cpu.weight" "$slice/memory.low" 2>/dev/null | xargs)" = "300 1610612736" ] || { echo "   The files are there, but systemd does not apply them yet."; return 1; }
}

undo() {   # undoes one step with its notes, which stay if something fails or has to wait, so that it can be repeated
  local notes=${STATE:?}/${step:?} path value code=0 resize='' later=''
  [ -e "$notes.files" ] || [ -e "$notes.values" ] || { echo "   It was not applied."; return 0; }
  touch "$notes.values" "$notes.files" "$notes.folders"
  while read -r _ path value; do
    [ ! -e "$path" ] || { echo "$value" >"$path"; } 2>/dev/null || { echo "   $path could not go back to $value"; code=1; }
  done <"$notes.values"
  if grep -qxF "$ZRAM_CONF" "$notes.files" && zram_is_large; then resize=1; fi
  while read -r path; do [[ $path == /etc/*/* ]] && rm -f "$ROOT$path" || code=1; done <"$notes.files"
  while read -r path; do rmdir "$ROOT$path" 2>/dev/null; done <"$notes.folders"
  case $step in
    memory) [ -z "$resize" ] || resize_zram || code=1 ;;
    priorities) reload_units || code=1 ;;
  esac
  [ $code != 0 ] || [ -n "$later" ] || rm -f "$notes.values" "$notes.files" "$notes.folders"
  return $code
}

if [ "${1:-}" = --list ]; then (cd "$HERE/files" && find etc -type f | LC_ALL=C sort | sed 's|^|/|'); exit; fi
action=apply; [ "${1:-}" != --undo ] || { action=undo; shift; }
if [ $# = 0 ]; then
  set -- "${STEPS[@]}"
  [ $action = apply ] || set -- priorities memory writes   # backwards: the first step may have created a folder that the next ones use
fi
for step in "$@"; do case " ${STEPS[*]} " in *" $step "*) ;; *) echo "There is no step called $step. They are: ${STEPS[*]}"; exit 2 ;; esac; done
[ -n "$ROOT" ] || [ "$(id -u)" = 0 ] || { echo "This needs sudo: sudo $0"; exit 1; }
USER_ID=$(id -u "$PS4_USER") || { echo "There is no user called $PS4_USER. See config.example."; exit 1; }
exec 9>"$ROOT/run/ps4-tuning.lock"
flock -n 9 || { echo "It is already being measured or tuned."; exit 1; }
mkdir -p "$STATE"; failed=()
for step in "$@"; do
  echo; echo "== $step"
  [ $action = undo ] && work=undo || work=$step
  if "$work"; then echo "   Done"; else failed+=("$step"); echo "   It has failed"; fi
done
sync   # a power cut must not take the notes and leave the settings
rmdir "$STATE" 2>/dev/null
echo
[ ${#failed[@]} = 0 ] || { echo "== STOPPED in: ${failed[*]}. It can be repeated."; exit 1; }
echo "== READY. No restart is needed."
