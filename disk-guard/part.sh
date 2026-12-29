# shellcheck shell=bash
# guard: which files it has and how it starts. Read by install.sh. The program itself is ps4-disk-guard.

guard_about() { echo "every disk that does not hold this Linux becomes read-only, except removable USB sticks, at every start and when one is connected"; }
guard_files() {
  echo "755 disk-guard/ps4-disk-guard /usr/local/sbin/ps4-disk-guard"
  echo "644 disk-guard/ps4-disk-guard.service /etc/systemd/system/ps4-disk-guard.service"
  echo "644 disk-guard/ps4-disk-guard-again.service /etc/systemd/system/ps4-disk-guard-again.service"
  echo "644 disk-guard/61-ps4-disk-guard.rules /etc/udev/rules.d/61-ps4-disk-guard.rules"
  [ -z "$PS4_WRITABLE_DISKS" ] || echo "644 make:writable_disks_text /etc/ps4-server/writable-disks"
}
guard_packages() { echo python3; }
guard_notes() {
  echo "Services: ps4-disk-guard, enabled and started at once, and ps4-disk-guard-again, once at each start and when a locked disk still has swap or a mount in use. It writes nothing to the disks: it only sets a flag in memory."
  echo "It stops accidents, not somebody who is root: root can clear the flag."
  echo "Removing it does not open the disks at once: they stay read-only until Linux starts again."
  echo "What it would do with the disks of this computer now:"
  writable_disks_text >"$WORK/writable-disks"
  if ! command -v python3 >/dev/null; then echo "  (python3 is missing, and it is needed to work it out: sudo apt-get install python3)"
  elif [ -d "$ROOT/sys/class/block" ] && [ -z "$ROOT" ]; then python3 -I "$HERE/disk-guard/ps4-disk-guard" plan "$WORK/writable-disks" || echo "  (it could not be worked out)"
  else echo "  (this is not Linux, or it is a test folder)"; fi
}

# This runs before any package is installed, and Ubuntu's smallest system has no python3.
guard_check() {
  [ -z "$ROOT" ] || return 0
  command -v python3 >/dev/null || stop "python3 is missing, and the guard needs it to look at the disks first. Nothing has been changed. Install it and repeat: sudo apt-get install python3"
  writable_disks_text >"$WORK/writable-disks"
  guard_asks check-list "PS4_WRITABLE_DISKS cannot have the console's own disk, nor a part of it. Nothing has been changed." \
    "Take it out of PS4_WRITABLE_DISKS."
  guard_asks check-fstab "the next start of Linux could stop half way. Nothing has been changed." \
    "Add \"ro\" or \"nofail\" to that line of /etc/fstab, or \"noauto\" if it is swap. If it is a disk of yours and not the console's own, you can also name it in PS4_WRITABLE_DISKS (see config.example)."
}
guard_asks() {   # CHECK WHAT_IT_MEANS WHAT_TO_DO
  local found code=0
  found=$(python3 -I "$HERE/disk-guard/ps4-disk-guard" "$1" "$WORK/writable-disks") || code=$?
  case $code in
    0) ;;
    1) stop "$2
$found
$3" ;;
    *) stop "the disks could not be checked, so nothing has been changed. The reason is above." ;;
  esac
}
guard_before() { :; }
guard_start() {
  run systemctl daemon-reload
  run udevadm control --reload
  run systemctl enable -q ps4-disk-guard.service ps4-disk-guard-again.service
  run systemctl restart ps4-disk-guard.service || stop "not every disk could be locked. The reason: journalctl -u ps4-disk-guard -n 20"
  case "$(ask cat /run/ps4-server/disk-guard)" in
    partial) echo "   Part of the console's own disk has to stay writable. The reason: sudo ps4-disk-guard plan" ;;
    locked) echo "   Every other disk is read-only now, except removable USB sticks" ;;
  esac
}
guard_stop() { run systemctl disable -q ps4-disk-guard.service ps4-disk-guard-again.service; }   # it is not stopped: that would not open anything
guard_after() {
  run systemctl daemon-reload
  run udevadm control --reload
  echo "   The disks stay read-only until Linux starts again"
}
