# shellcheck shell=bash
# agents: private screens for Claude Code and Codex, from t3os (see CHANGES.md), and their guide. Read by install.sh.
# The look of Openbox (openbox_text) and the way Chrome is installed come from t3os-desktop-setup of t3os.

SCREENS="t3os-display.service t3os-wm.service t3os-panel.service t3os-spaced.service"
CHROME=https://dl.google.com/linux/direct/google-chrome-stable_current_$(processor).deb

agents_about() { echo "Claude Code and Codex, a private screen for each session, their updates and their guide"; }
agents_danger() { echo "With this part, an agent that works in a sandbox can leave it, and do anything that $PS4_USER can do. If $PS4_USER uses sudo without a password, that is everything."; }
agents_files() {
  local path mode
  (cd "$HERE/agents/files" && find . -type f | LC_ALL=C sort) | while read -r path; do
    path=${path#./} mode=644
    case $path in usr/local/bin/* | usr/local/lib/t3os/panel) mode=755 ;; esac
    echo "$mode agents/files/$path /$path"
  done
  echo "644 agents/LICENSE /usr/local/share/t3os/LICENSE"
  echo "644 make:openbox_text /etc/xdg/t3os/openbox-rc.xml"
  echo "644 agents/AGENTS.md.in /etc/t3os/AGENTS.md"
  echo "644 agents/AGENTS.md.in /etc/claude-code/CLAUDE.md"
  echo "644 make:codex_text /etc/codex/managed_config.toml"
}
agents_packages() {
  echo nodejs npm python3 openbox tint2 feh xterm xdotool x11-utils x11-xserver-utils imagemagick tigervnc-standalone-server tigervnc-tools \
    tigervnc-viewer libgtk-3-bin at-spi2-core dbus-user-session fontconfig fonts-liberation fonts-noto-mono bubblewrap git ripgrep curl ca-certificates
}
agents_notes() {
  agents_danger
  echo "Because of that, the installation asks for a \"yes\" before it changes anything."
  echo "Services of $PS4_USER: ${SCREENS//.service/}. They start with the console, because $PS4_USER keeps its services without signing in (linger)."
  echo "Service of the system: t3os-update-agents. It installs the latest Claude Code and Codex with npm now, and updates them each hour, as root."
  echo "From dl.google.com, unless it is there: Google Chrome. Its package also adds Google's own list to apt."
  echo "The desktop tools are added to ~/.claude.json and ~/.codex/config.toml. Codex can look at its screen without asking. To open programs, type or use the mouse it follows the approvals of its session."
  echo "The screens listen only inside the console and have a password, made here: ~/.config/t3os/screens-password. Each one has its own X11 key, against other accounts."
  if [ "$PS4_SHARE_SCREENS" = yes ]; then echo "PS4_SHARE_SCREENS=yes: with Tailscale, every device in your tailnet can reach the screens of the agents, with that password of eight characters."
  else echo "They are not shared with Tailscale (PS4_SHARE_SCREENS)."; fi
  echo "Browsers need user namespaces for their sandbox, and Ubuntu closes them. This opens them for every program (90-ps4-agents.conf). Removing the part closes them again."
  echo "T3 Code is not installed by this. Its page: https://github.com/pingdotgg/t3code"
  echo "The guard is installed first, if it is missing."
}

# Openbox with the look of t3os and only one desktop.
openbox_text() {
  if [ -n "$ROOT" ] && [ ! -e "$ROOT/etc/xdg/openbox/rc.xml" ]; then echo "<!-- made from /etc/xdg/openbox/rc.xml, which is not in this test folder -->"; return; fi
  sed -e 's|<name>Clearlooks</name>|<name>t3os</name>|' -e 's|<titleLayout>.*</titleLayout>|<titleLayout>LIMC</titleLayout>|' \
    -e 's|<name>sans</name>|<name>IBM Plex Sans Condensed Medium</name>|' -e 's|<size>[89]</size>|<size>11</size>|' \
    -e 's|<weight>bold</weight>|<weight>normal</weight>|' -e 's|<animateIconify>yes|<animateIconify>no|' -e 's|<number>4</number>|<number>1</number>|' \
    -e 's|<file>menu.xml</file>|<file>/etc/xdg/t3os/openbox-menu.xml</file>|' \
    -e 's|</keyboard>|<keybind key="W-a"><action name="ShowMenu"><menu>root-menu</menu><position><x>0</x><y>-28</y></position></action></keybind></keyboard>|' \
    "$ROOT/etc/xdg/openbox/rc.xml"
}
codex_text() { render agents/AGENTS.md.in >"$WORK/guide" && python3 -I "$HERE/agents/codex_settings.py" managed "$WORK/guide"; }

install_chrome() {
  ! ask command -v google-chrome-stable >/dev/null || return 0
  echo "   Google Chrome"
  run curl -fsSL -o "$WORK/chrome.deb" "$CHROME"
  chmod 755 "$WORK"   # apt reads the file as a user of its own
  run apt-get install -y -q --no-install-recommends -o DPkg::Lock::Timeout=600 "$WORK/chrome.deb"
}
# The screens only listen inside the console, and still ask for this. VNC reads 8 characters at most.
screens_password() {
  local folder=$USER_HOME/.config/t3os
  [ ! -s "$folder/vncpasswd" ] || return 0
  # shellcheck disable=SC2016 # it runs as the other user
  run as_user bash -c 'umask 077; mkdir -p "$1"; cd "$1"
    python3 -I -c "import secrets; print(\"\".join(secrets.choice(\"abcdefghjkmnpqrstuvwxyz23456789\") for _ in range(8)), end=\"\")" >screens-password
    vncpasswd -f <screens-password >vncpasswd' - "$folder"
}

# It is asked once: a repetition of an installation has been accepted already.
agents_check() {
  local answer=''
  ! is_installed agents || return 0
  echo; agents_danger
  echo "Type yes to install it anyway:"
  read -r answer || true
  [ "$answer" = yes ] || stop "the part of the agents was not accepted. Nothing has been changed."
}
agents_before() {
  ! is_installed agents || return 0
  remember linger "$([ -e "$ROOT/var/lib/systemd/linger/$PS4_USER" ] && echo yes || echo no)"
  remember_kernel agents agents/files/etc/sysctl.d/90-ps4-agents.conf
}
agents_start() {
  local unit
  install_chrome
  screens_password
  run systemd-tmpfiles --create /etc/tmpfiles.d/t3os-spaces.conf
  run sysctl -q -e -p /etc/sysctl.d/90-ps4-agents.conf
  run fc-cache -f
  run systemctl daemon-reload
  echo "   Claude Code and Codex, from npm"
  run systemctl start t3os-update-agents.service || stop "Claude Code or Codex could not be installed. The reason: journalctl -u t3os-update-agents -n 30"
  run systemctl enable -q --now t3os-update-agents.timer
  run loginctl enable-linger "$PS4_USER"
  [ -n "$ROOT" ] || wait_for_user_services
  run as_user systemctl --user daemon-reload
  # Not for every user (--global): the first one to sign in would take the main screen, and the others would have none.
  # shellcheck disable=SC2086 # one word for each service
  run as_user systemctl --user enable -q $SCREENS
  # shellcheck disable=SC2086
  run as_user systemctl --user restart $SCREENS
  run as_user claude mcp remove --scope user desktop >/dev/null 2>&1 || true
  run as_user claude mcp add --scope user desktop -- /usr/bin/python3 /usr/local/lib/t3os/desktop_mcp.py
  codex_desktop add
  [ -z "$ROOT" ] || return 0
  sleep 3   # one that cannot work has stopped by then
  for unit in $SCREENS; do
    as_user systemctl --user is-active -q "$unit" || stop "$unit has not started. The reason: journalctl --user -u $unit -n 20 (as $PS4_USER)"
  done
}
wait_for_user_services() {
  local try
  for try in 1 2 3 4 5 6 7 8 9 10; do [ ! -S "/run/user/$USER_ID/systemd/private" ] || return 0; sleep 1; done
  stop "the services of $PS4_USER have not started after $try seconds. The reason: systemctl status user@$USER_ID"
}
# The clone may be in a folder that this user cannot read, so the program goes in through the pipe.
codex_desktop() { run as_user python3 -I - "$1" "$USER_HOME/.codex/config.toml" <"$HERE/agents/codex_settings.py"; }

agents_stop() {
  run as_user claude mcp remove --scope user desktop >/dev/null 2>&1 || true
  codex_desktop remove
  run systemctl disable -q --now t3os-update-agents.timer
  # shellcheck disable=SC2086 # one word for each service
  run as_user systemctl --user stop $SCREENS 't3os-space-*.slice' || true
  run as_user /usr/local/bin/t3os-space unshare || true
  # shellcheck disable=SC2086
  run as_user systemctl --user disable -q $SCREENS || true
}
agents_after() {
  if [ "$(recall linger)" = no ]; then run loginctl disable-linger "$PS4_USER" || true; fi
  recall_kernel agents
  run systemctl daemon-reload
  run rm -rf "$USER_HOME/.config/t3os/vncpasswd" "$USER_HOME/.config/t3os/screens-password" "$USER_HOME/.config/t3os/main.xauth" "$USER_HOME/.cache/t3os"
  run rmdir "$USER_HOME/.config/t3os" 2>/dev/null || true
  echo "   Claude Code, Codex and Google Chrome stay. So do their sessions and your projects"
}
