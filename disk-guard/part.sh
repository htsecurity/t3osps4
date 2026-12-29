# shellcheck shell=bash
# guard: which files it has and how it starts. Read by install.sh. The program itself is ps4-disk-guard.

guard_about() { echo "every disk that does not hold this Linux becomes read-only, at every start and when one is connected"; }
guard_files() {
  echo "755 disk-guard/ps4-disk-guard /usr/local/sbin/ps4-disk-guard"
  echo "644 disk-guard/ps4-disk-guard.service /etc/systemd/system/ps4-disk-guard.service"
  echo "644 disk-guard/61-ps4-disk-guard.rules /etc/udev/rules.d/61-ps4-disk-guard.rules"
  [ -z "$PS4_WRITABLE_DISKS" ] || echo "644 make:writable_disks_text /etc/ps4-server/writable-disks"
}
guard_packages() { echo python3; }
guard_notes() {
  echo "Service: ps4-disk-guard, enabled and started at once. It writes nothing to the disks: it only sets a flag in memory."
  echo "It stops accidents, not somebody who is root: root can clear the flag."
  echo "Removing it does not open the disks at once: they stay read-only until Linux starts again."
  echo "What it would do with the disks of this computer now:"
  writable_disks_text >"$WORK/writable-disks"
  if [ -d "$ROOT/sys/class/block" ] && [ -z "$ROOT" ]; then python3 -I "$HERE/disk-guard/ps4-disk-guard" plan "$WORK/writable-disks" || echo "  (it could not be worked out)"
  else echo "  (this is not Linux, or it is a test folder)"; fi
}

guard_check() {
  local found
  [ -z "$ROOT" ] || return 0
  writable_disks_text >"$WORK/writable-disks"
  found=$(python3 -I "$HERE/disk-guard/ps4-disk-guard" check-fstab "$WORK/writable-disks") && return
  stop "the next start of Linux could stop half way. Nothing has been changed.
$found
Add \"ro\" or \"nofail\" to that line of /etc/fstab, or name the disk in PS4_WRITABLE_DISKS (see config.example)."
}
guard_before() { :; }
guard_start() {
  run systemctl daemon-reload
  run udevadm control --reload
  run systemctl enable -q ps4-disk-guard.service
  run systemctl restart ps4-disk-guard.service || stop "not every disk could be locked. The reason: journalctl -u ps4-disk-guard -n 20"
  case "$(ask cat /run/ps4-server/disk-guard)" in
    partial) echo "   Part of the console's own disk has to stay writable. The reason: sudo ps4-disk-guard plan" ;;
    locked) echo "   Every other disk is read-only now" ;;
  esac
}
guard_stop() { run systemctl disable -q ps4-disk-guard.service; }   # it is not stopped: that would not open anything
guard_after() {
  run systemctl daemon-reload
  run udevadm control --reload
  echo "   The disks stay read-only until Linux starts again"
}
