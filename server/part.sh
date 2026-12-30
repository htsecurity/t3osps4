# shellcheck shell=bash
# panel: the phone panel, light and fan, codes, TV menu and shared folder. Read by install.sh.

GO_NEEDED=1.26   # server/panel/go.mod
SHARED_FOLDERS="Movies Series Music Photos Documents"

# Go writes notes of its own in the home of who runs it.
go_apart() { env HOME="$WORK/home" XDG_CONFIG_HOME="$WORK/home" XDG_CACHE_HOME="$WORK/home" go "$@"; }
go_is_enough() { local have; have=$(go_apart env GOVERSION 2>/dev/null) || return; [ "$(printf '%s\n' "$GO_NEEDED" "${have#go}" | sort -V | head -n 1)" = "$GO_NEEDED" ]; }

panel_about() { echo "phone panel, light and fan, codes, TV menu and shared folder"; }
has_graphics_group() { grep -q '^render:' "$ROOT/etc/group" 2>/dev/null; }   # Ubuntu makes it for the graphics files in /dev
panel_files() {
  local path mode
  echo "755 make:build_panel /usr/local/bin/ps4-panel"
  for path in lib/ps4-server/common.sh sbin/ps4-light-fan sbin/ps4-fan-guard sbin/ps4-request sbin/ps4-house-code sbin/ps4-code bin/ps4-status bin/ps4-menu; do
    mode=755; [ "$path" != lib/ps4-server/common.sh ] || mode=644
    echo "$mode server/files/usr/local/$path /usr/local/$path"
  done
  for path in systemd/system/{ps4-house-code.service,ps4-request.path,ps4-request.service,ps4-light-fan.service,ps4-fan-guard.service} \
    profile.d/ps4-menu.sh sysctl.d/80-ps4-tv.conf avahi/services/ps4.service; do
    echo "644 server/files/etc/$path /etc/$path"
  done
  echo "644 server/files/etc/systemd/system/ps4-panel.service.in /etc/systemd/system/ps4-panel.service"
  # systemd does not start a service that asks for a group that is not there.
  ! has_graphics_group || echo "644 server/files/etc/systemd/system/ps4-panel.service.d/graphics.conf /etc/systemd/system/ps4-panel.service.d/graphics.conf"
  echo "644 server/files/etc/samba/smb.conf.in /etc/samba/smb.conf"
  [ "$PS4_TV_AUTOLOGIN" != yes ] || echo "644 server/files/etc/systemd/system/getty@tty1.service.d/ps4-autologin.conf.in /etc/systemd/system/getty@tty1.service.d/ps4-autologin.conf"
  [ -z "$PS4_KEYBOARD" ] || echo "644 make:keyboard_text /etc/default/keyboard"
}
panel_packages() {
  echo samba samba-vfs-modules avahi-daemon qrencode curl kbd console-setup iproute2 python3
  go_is_enough || echo golang-go   # only to build the panel. It can be removed afterwards
}
panel_notes() {
  echo "Services: ps4-panel, ps4-house-code, ps4-request, ps4-light-fan and ps4-fan-guard, enabled and started. smbd and avahi-daemon, enabled and restarted."
  echo "The panel listens on port 80 of the home network without encryption. Its user has no privileges."
  echo "ps4-fan-guard runs as root all the time. It puts the fan at its maximum when memory runs out or the chip overheats. Without a driver for the fan it closes at once."
  if has_graphics_group; then echo "The panel may read the graphics chip (group render), to show how busy it is. Nothing else in /dev is open to it."
  else echo "There is no group called render, so the statistics page will not show the graphics."; fi
  echo "One code is made on this console for the panel and the shared folder. $PS4_USER gets it as the password for Samba; if it had one already, it is replaced."
  echo "Shared folder: $PS4_SHARE_DIR, for $PS4_USER. Inside, if they are missing: $SHARED_FOLDERS. It is never deleted."
  echo "The TV shows the menu the next time that $PS4_USER signs in on it."
  [ -z "$PS4_TIMEZONE" ] || echo "Time zone: $PS4_TIMEZONE."
  [ -z "$PS4_KEYBOARD" ] || echo "Keyboard of the TV: $PS4_KEYBOARD."
  [ "$PS4_TV_AUTOLOGIN" != yes ] || echo "The TV signs in alone as $PS4_USER, without a password."
}

# Nothing is downloaded: the panel only uses Go's own library.
build_panel() {
  go_is_enough || stop "the panel needs Go $GO_NEEDED or newer to be built."
  (cd "$HERE/server/panel" && export GOOS=linux GOAMD64=v1 CGO_ENABLED=0 GOTOOLCHAIN=local GOPROXY=off GOFLAGS=-mod=readonly GOCACHE="$WORK/go" \
    && GOARCH=$(processor) go_apart build -buildvcs=false -trimpath -ldflags='-s -w' -o "$WORK/ps4-panel" .) && cat "$WORK/ps4-panel"
}
keyboard_text() {
  local now=$ROOT/etc/default/keyboard
  if grep -q '^XKBLAYOUT=' "$now" 2>/dev/null; then sed -e "s/^XKBLAYOUT=.*/XKBLAYOUT=\"$PS4_KEYBOARD\"/" -e 's/^XKBVARIANT=.*/XKBVARIANT=""/' "$now"
  else printf 'XKBMODEL="pc105"\nXKBLAYOUT="%s"\nXKBVARIANT=""\nXKBOPTIONS=""\nBACKSPACE="guess"\n' "$PS4_KEYBOARD"; fi
}

# The console keeps a copy of the keyboard's map, and it has to follow the file, also when the file goes back.
keyboard_now() { KEYBOARD_WAS=$(cat "$ROOT/etc/default/keyboard" 2>/dev/null || true); }
keyboard_changed() {   # setupcon only compares dates, and a file that comes back brings its old one
  [ "$KEYBOARD_WAS" = "$(cat "$ROOT/etc/default/keyboard" 2>/dev/null)" ] && return
  [ ! -e "$ROOT/etc/default/keyboard" ] || touch "$ROOT/etc/default/keyboard"
  run setupcon -k --save-only || true
}

panel_check() {
  local folder=$ROOT$PS4_SHARE_DIR
  [ ! -e "$folder" ] || [ -d "$folder" ] || stop "$PS4_SHARE_DIR is not a folder."
  [ -z "$PS4_TIMEZONE" ] || [ -n "$ROOT" ] || [ -e "/usr/share/zoneinfo/$PS4_TIMEZONE" ] || stop "there is no time zone called $PS4_TIMEZONE. The list: timedatectl list-timezones"
  is_installed panel || [ -z "$(ask ss -Hltn 'sport = :80')" ] || stop "another program already uses port 80, and the panel needs it. Which one: sudo ss -ltnp 'sport = :80'"
}
panel_before() {
  local name
  if ! is_installed panel; then
    remember smbd "$(ask systemctl is-enabled smbd.service || true)"
    remember avahi "$(ask systemctl is-enabled avahi-daemon.service || true)"
    remember samba-user "$(ask pdbedit -L | grep "^$PS4_USER:" >/dev/null && echo there || echo missing)"
  fi
  is_installed panel || remember_kernel panel server/files/etc/sysctl.d/80-ps4-tv.conf
  # Noted when it is changed, which can be in a repetition: the settings of the last installation may not have it any more.
  [ -z "$PS4_TIMEZONE" ] || remember timezone "$(ask timedatectl show -p Timezone --value || true)"
  keyboard_now
  if [ ! -d "$ROOT$PS4_SHARE_DIR" ]; then run install -d -m 775 -o "$PS4_USER" -g "$USER_GROUP" "$PS4_SHARE_DIR"; fi
  for name in $SHARED_FOLDERS; do
    [ -d "$ROOT$PS4_SHARE_DIR/$name" ] || run install -d -m 775 -o "$PS4_USER" -g "$USER_GROUP" "$PS4_SHARE_DIR/$name"
  done
}
panel_start() {
  local try
  [ -z "$PS4_TIMEZONE" ] || run timedatectl set-timezone "$PS4_TIMEZONE"
  keyboard_changed
  run sysctl -q -e -p /etc/sysctl.d/80-ps4-tv.conf
  run systemctl daemon-reload
  run systemctl enable -q ps4-house-code.service ps4-panel.service ps4-request.path ps4-light-fan.service ps4-fan-guard.service smbd.service avahi-daemon.service
  run systemctl restart ps4-house-code.service
  run systemctl restart ps4-panel.service ps4-request.path ps4-light-fan.service ps4-fan-guard.service smbd.service avahi-daemon.service
  [ -z "$ROOT" ] || return 0
  for try in 1 2 3 4 5 6 7 8 9 10; do
    if curl -fsS -m 5 -o /dev/null http://localhost/health 2>/dev/null; then echo "   The panel answers. How to get in: sudo ps4-code"; return; fi
    sleep 1
  done
  stop "the panel does not answer after $try seconds. The reason: journalctl -u ps4-panel -n 20"
}

panel_stop() {
  keyboard_now
  # On its own and first: in danger it would put the maximum again after ps4-light-fan has put the usual target back.
  run systemctl disable -q --now ps4-fan-guard.service
  run systemctl disable -q --now ps4-panel.service ps4-request.path ps4-light-fan.service ps4-house-code.service
}
panel_after() {
  local smbd avahi user timezone
  smbd=$(recall smbd) avahi=$(recall avahi) user=$(recall samba-user) timezone=$(recall timezone)
  if [ "$user" = missing ]; then run smbpasswd -x "$PS4_USER" || true
  elif [ "$user" = there ] && [ -e "$STATE/house-code" ]; then echo "   The Samba password of $PS4_USER was changed to the code of the house, and the old one cannot come back. Set yours again: sudo smbpasswd $PS4_USER"; fi
  if [ "$smbd" = enabled ]; then run systemctl restart smbd.service || true; else run systemctl disable -q --now smbd.service || true; fi
  if [ "$avahi" = enabled ]; then run systemctl restart avahi-daemon.service || true; else run systemctl disable -q --now avahi-daemon.service avahi-daemon.socket || true; fi
  [ -z "$timezone" ] || run timedatectl set-timezone "$timezone"
  keyboard_changed
  recall_kernel panel
  run systemctl daemon-reload
  run rm -rf /var/lib/private/ps4-panel /var/lib/ps4-panel   # who had entered
  rm -f "$STATE/house-code" "$STATE/light" "$STATE/fan"
  echo "   $PS4_SHARE_DIR and what is inside stay where they are"
}
