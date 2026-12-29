#!/bin/bash
# Measures this Linux before and after tune.sh. Runs on the console and changes no setting. About five minutes, without using it meanwhile.
#   measure.sh LABEL [TEST...]     LABEL is "before", "after" or any other word; without tests, all of them
#   measure.sh compare [A] [B]     without labels, before and after. With several runs of one label, the middle one counts
# Every result is one JSON line in /var/lib/ps4-measures/results.jsonl. The list of small files stays there too: it must be the same each time.
set -uo pipefail
umask 022
export LC_ALL=C
ROOT=   # the tests put a folder here
HERE=$(cd "$(dirname "$0")" && pwd)
# shellcheck source=server/files/usr/local/lib/ps4-server/common.sh
. "$HERE/../server/files/usr/local/lib/ps4-server/common.sh"
DATA=$ROOT/var/lib/ps4-measures SYS=$ROOT/sys PROC=$ROOT/proc
RESULTS=$DATA/results.jsonl
TESTS=(state processor video memory disk files open chrome t3)
T3_CODE=http://127.0.0.1:3773/

as_user() { runuser -u "$PS4_USER" -- env HOME="$USER_HOME" USER="$PS4_USER" XDG_RUNTIME_DIR="/run/user/$(id -u "$PS4_USER")" "$@"; }
secs() { local TIMEFORMAT=%R; { time "$@" >/dev/null 2>&1; } 2>&1; }   # seconds that a command takes
clean() { tr -d '"\\[:cntrl:]' <<<"$1"; }
# out NAME VALUE [UNIT] [more|less] [NOTE]: which one is better, more or less. Text and empty values are not compared.
out() {
  local value=${2:-} note
  note=$(clean "${5:-}")
  if [ -z "$value" ]; then value=null; echo "   $1: not measured. $note"
  else
    echo "   $1: $(clean "$value") ${3:-}${note:+  ($note)}"
    [[ $value =~ ^[0-9]+(\.[0-9]+)?$ ]] && [ -n "${3:-}" ] || value="\"$(clean "$value")\""
  fi
  printf '{"date":"%s","label":"%s","test":"%s","name":"%s","value":%s,"unit":"%s","better":"%s","note":"%s"}\n' \
    "$(date +%Y-%m-%dT%H:%M:%S%z)" "$label" "$test" "$1" "$value" "${3:-}" "${4:-}" "$note" >>"$RESULTS"
}
# need NAME TOOL...: says which tool is missing, and the test is left out.
need() { local name=$1 tool; shift; for tool in "$@"; do command -v "$tool" >/dev/null || { out "$name" "" "" "" "$tool is missing"; return 1; }; done; }
drop_caches() { echo 3 2>/dev/null >/proc/sys/vm/drop_caches; }
clock() { cat "$SYS/devices/system/cpu/cpu0/cpufreq/cpuinfo_avg_freq" 2>/dev/null || cat "$SYS/devices/system/cpu/cpu0/cpufreq/scaling_cur_freq" 2>/dev/null; }

state() {   # how the console is right now: text, nothing to run
  local path disk
  out "Clock of the system" "$(cat "$SYS/devices/system/clocksource/clocksource0/current_clocksource" 2>/dev/null)"
  out "Processor mode" "$(cat "$SYS/devices/system/cpu/cpu0/cpufreq/scaling_governor" 2>/dev/null)"
  for path in "$SYS"/block/sd[a-z]; do
    [ -e "$path/queue/scheduler" ] || continue; disk=${path##*/}
    out "Queue of disk $disk" "$(sed 's/.*\[\(.*\)\].*/\1/' "$path/queue/scheduler")"
    out "Read ahead of disk $disk" "$(cat "$path/queue/read_ahead_kb") KB"
  done
  out "Compressed memory" "$(awk '{printf "%d MB", $1 / 1048576}' "$SYS/block/zram0/disksize" 2>/dev/null)"
  out "Most data waiting to be written" "$(awk 'NR == 1 && $1 > 0{printf "%d MB", $1 / 1048576; exit} NR == 2{print $1 " % of memory"}' "$PROC/sys/vm/dirty_bytes" "$PROC/sys/vm/dirty_ratio" 2>/dev/null)"
  out "Temperature" "$(cat "$SYS"/class/hwmon/hwmon*/temp1_input 2>/dev/null | sort -n | tail -1 | awk '{printf "%.0f", $1 / 1000}')" "°C"
}
processor() {
  need "Processor" openssl || return
  # shellcheck disable=SC2016 # it is a program for awk
  local one eight mhz speed='{v = $NF; sub(/k$/, "", v); if (v > 0) printf "%.0f", v / 1000}'
  one=$(openssl speed -seconds 6 -bytes 16384 sha256 2>/dev/null | tail -1 | awk "$speed")
  out "Processor, one core" "$one" MB/s more
  openssl speed -seconds 15 -bytes 16384 -multi 8 sha256 >"$WORK/speed" 2>/dev/null &
  sleep 10; mhz=$(clock); wait $!
  eight=$(tail -1 "$WORK/speed" | awk "$speed")
  out "Processor, eight cores" "$eight" MB/s more "${one:+$(awk "BEGIN{printf \"%.1f\", ${eight:-0} / $one}") times one core}"
  out "Frequency with the eight busy" "${mhz:+$((mhz / 1000))}" MHz more "far below 1600 means heat"
}
video() {
  local name="Encode 10 s of video" t
  need "$name" ffmpeg || return
  t=$(secs timeout 180 ffmpeg -v error -f lavfi -i testsrc2=s=1920x1080:r=30:d=10 -c:v libx264 -preset medium -crf 20 -pix_fmt yuv420p -f null -) || { out "$name" "" "" "" "ffmpeg has failed"; return; }
  out "$name" "$t" s less
}
memory() {
  need "Copy in memory" python3 || return
  out "Copy in memory" "$(python3 -I -c 'import time;a=bytearray(256<<20);b=bytearray(256<<20);b[:]=a;t=time.perf_counter();[b.__setitem__(slice(None),a) for _ in range(20)];print(round(20*.268/(time.perf_counter()-t),2))')" GB/s more
}
disk() {
  local name="Disk, one long read" from dd=dd
  from=$(findmnt -no SOURCE /)
  [ -b "$from" ] || { out "$name" "" "" "" "the disk of Linux was not found"; return; }
  ! command -v gnudd >/dev/null || dd=gnudd   # the other dd of Ubuntu 26.04 fails with iflag=direct
  out "$name" "$($dd if="$from" of=/dev/null bs=1M count=1024 iflag=direct 2>&1 | awk '/copied/{printf "%.1f", $1 / 1e6 / $(NF-3)}')" MB/s more
}
files() {
  local list=$DATA/list t
  if [ ! -s "$list" ]; then
    echo "   Making the list of files (a minute or two, only the first time)..."
    find /usr/lib /usr/share -xdev -type f -size -33k 2>/dev/null | awk 'NR % 20 == 0 && n++ < 800' >"$list.new" && mv "$list.new" "$list"
  fi
  sync; drop_caches || { out "Disk, small files" "" "" "" "the memory of the disk could not be emptied"; return; }
  # shellcheck disable=SC2016 # the inner shell fills it in
  t=$(secs bash -c 'tr "\n" "\0" <"$1" | xargs -0 cat' - "$list")
  out "Disk, small files" "$t" s less "$(wc -l <"$list") files"
}
open() {   # opens Blender while 3 GB are being written
  local name="Open Blender with a busy disk" t free
  need "$name" blender || return
  free=$(df --output=avail -BG /var/tmp | tail -1 | tr -dc 0-9)
  [ "$free" -ge 6 ] || { out "$name" "" "" "" "it needs 6 GB free"; return; }
  dd if=/dev/zero of="$WORK/load" bs=1M count=3000 conv=fsync 2>"$WORK/dd" & load=$!
  # No sync here: it would wait until the whole load is written, and the load is the point.
  sleep 6; drop_caches; t=$(secs as_user timeout 180 blender -b --version) || t=''
  wait $load; load=''; rm -f "$WORK/load"
  out "$name" "$t" s less
  out "Writing meanwhile" "$(awk '/copied/{printf "%.1f", $1 / 1e6 / $(NF-3)}' "$WORK/dd")" MB/s more
}
chrome() {
  local i t=()
  need "Chrome, first time" google-chrome-stable || return
  for i in 0 1 2; do t[i]=$(secs as_user timeout 90 google-chrome-stable --headless=new --user-data-dir="$OF_USER/chrome" --dump-dom about:blank) || t[i]=''; done
  out "Chrome, first time" "${t[0]}" s less
  out "Chrome, the next ones" "$([ -z "${t[1]}" ] || [ -z "${t[2]}" ] || awk "BEGIN{printf \"%.2f\", (${t[1]} + ${t[2]}) / 2}")" s less
}
t3() {   # how long T3 Code takes to answer while the services of the system use every core
  local name="T3 Code with everything busy" times
  need "$name" curl openssl systemd-run || return
  curl -s -o /dev/null --max-time 5 "$T3_CODE" || { out "$name" "" "" "" "T3 Code does not answer at $T3_CODE"; return; }
  unit=ps4-measure-load
  systemd-run -q --collect --unit=$unit --slice=system.slice openssl speed -seconds 14 -bytes 16384 -multi 8 sha256 2>/dev/null || { unit=''; out "$name" "" "" "" "the load could not be started"; return; }
  sleep 2; times=$(for _ in 1 2 3 4 5 6 7 8 9 10; do curl -s -o /dev/null --max-time 10 -w '%{time_total}\n' "$T3_CODE"; done | sort -n)
  systemctl stop $unit 2>/dev/null; unit=''
  out "$name" "$(sed -n 5p <<<"$times" | awk '{printf "%.0f", $1 * 1000}')" ms less
  out "T3 Code, the slowest answer" "$(tail -1 <<<"$times" | awk '{printf "%.0f", $1 * 1000}')" ms less
}

[ $# -ge 1 ] || { echo "Usage: measure.sh before|after [TEST...]  or  measure.sh compare. Tests: ${TESTS[*]}"; exit 2; }
if [ "$1" = compare ]; then
  [ -s "$RESULTS" ] || { echo "There are no measurements yet."; exit 1; }
  exec python3 -I "$HERE/table.py" "$RESULTS" "${2:-before}" "${3:-after}"
fi
label=$1; shift
[[ $label =~ ^[a-z0-9-]+$ ]] || { echo "The label can only have lower case letters, numbers and hyphens."; exit 2; }
[ $# -gt 0 ] || set -- "${TESTS[@]}"
for test in "$@"; do case " ${TESTS[*]} " in *" $test "*) ;; *) echo "There is no test called $test. They are: ${TESTS[*]}"; exit 2 ;; esac; done
[ -n "$ROOT" ] || [ "$(id -u)" = 0 ] || { echo "This needs sudo: sudo $0 $label"; exit 1; }
USER_HOME=$(getent passwd "$PS4_USER" | cut -d : -f 6)
exec 9>"$ROOT/run/ps4-tuning.lock"
flock -n 9 || { echo "It is already being measured or tuned."; exit 1; }
mkdir -p "$DATA" "$ROOT/var/tmp"
rm -rf "$ROOT"/var/tmp/ps4-measure.*   # up to 3 GB that a power cut left behind. The lock says that nobody is using it
WORK=$(mktemp -d "$ROOT/var/tmp/ps4-measure.XXXXXX") || exit 1
load='' unit=''
finish() { [ -z "$load" ] || kill "$load" 2>/dev/null; [ -z "$unit" ] || systemctl stop "$unit" 2>/dev/null; wait; rm -rf "${WORK:?}"; }
trap finish EXIT; trap 'exit 130' INT TERM HUP
# Root writes in WORK, so it stays root's: in a folder of the user, a link with the right name would
# make root write over any file. The user can only go through it, to the folder that is theirs.
OF_USER=$WORK/user
chmod 711 "$WORK" && install -d -m 700 -o "$PS4_USER" "$OF_USER" || exit 1
# Without /dev/null, ffmpeg touches the terminal from the background group of `timeout`, and both stop for ever.
for test in "$@"; do echo; echo "== $test"; "$test" 9>&- </dev/null; done
echo; python3 -I "$HERE/table.py" "$RESULTS" "$label"
echo; echo "== READY. Saved in $RESULTS"
