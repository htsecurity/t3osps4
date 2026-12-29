# shellcheck shell=bash
# The settings: where they come from, and which values are accepted. Read by install.sh.

SETTINGS="PS4_USER PS4_LANGUAGE PS4_TIMEZONE PS4_KEYBOARD PS4_SHARE_DIR PS4_PROJECTS_DIR PS4_SSH_KEY PS4_TV_AUTOLOGIN PS4_WRITABLE_DISKS PS4_SHARE_SCREENS"

# What each setting may be. These values end up in files that root reads, so nothing else gets through.
pattern_of() {
  local path='/[A-Za-z0-9._/-]+'
  case $1 in
    PS4_USER) echo '^[a-z_][a-z0-9_-]{0,31}$' ;;
    PS4_LANGUAGE) echo '^(auto|en|es)$' ;;
    PS4_TIMEZONE) echo '^([A-Za-z0-9_+-]+(/[A-Za-z0-9_+-]+){0,2})?$' ;;
    PS4_KEYBOARD) echo '^([a-z]{2,8})?$' ;;
    PS4_SHARE_DIR) echo "^$path\$" ;;
    PS4_PROJECTS_DIR) echo "^~?$path\$" ;;
    PS4_SSH_KEY) echo "^(~?$path)?\$" ;;
    PS4_TV_AUTOLOGIN | PS4_SHARE_SCREENS) echo '^(yes|no)$' ;;
    PS4_WRITABLE_DISKS) echo '^(/dev/disk/by-id/[A-Za-z0-9._:+=-]+( |$))*$' ;;
    *) return 1 ;;
  esac
}

# The file is read, never run: it is a list of NAME=value, not a program.
read_settings() {   # FILE
  local line name value pattern number=0
  while IFS= read -r line || [ -n "$line" ]; do
    number=$((number + 1))
    case $line in '' | '#'*) continue ;; esac
    name=${line%%=*} value=${line#*=}
    value=${value#\'} value=${value%\'}   # install.sh writes them with quotes
    pattern=$(pattern_of "$name") || stop "$1, line $number: there is no setting called \"$name\". See config.example."
    [[ $value =~ $pattern ]] || stop "$1, line $number: $name cannot be \"$value\". See config.example."
    case /$value/ in */../*) stop "$1, line $number: $name cannot have \"..\" in it." ;; esac
    printf -v "$name" %s "$value"
  done <"$1"
}

# The defaults first, and then your choices over them: --config FILE, the file "config" next to
# install.sh, or what was installed the last time.
load_settings() {   # [FILE]
  local file=${1:-}
  read_settings "$HERE/config.example"
  if [ -n "$file" ]; then [ -r "$file" ] || stop "$file cannot be read."
  elif [ -r "$HERE/config" ]; then file=$HERE/config
  elif [ -r "$ROOT/etc/ps4-server/config" ]; then file=$ROOT/etc/ps4-server/config; fi
  if [ -n "$file" ]; then read_settings "$file"; fi
  # shellcheck disable=SC2034 # install.sh says it in the plan
  SETTINGS_FROM=${file:-the defaults of config.example}
}

settings_text() {
  local name
  echo "# Written by install.sh. To change it, edit the config next to install.sh and install again."
  for name in $SETTINGS; do echo "$name='${!name}'"; done
}
writable_disks_text() {
  echo "# Disks that ps4-disk-guard leaves writable. Written by install.sh from PS4_WRITABLE_DISKS."
  tr ' ' '\n' <<<"$PS4_WRITABLE_DISKS" | sed '/^$/d'
}
