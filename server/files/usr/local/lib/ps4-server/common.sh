# shellcheck shell=sh disable=SC2034 # the programs that source this use what it sets
# Settings and language for the shell programs of the home server. ROOT comes from them.

# install.sh checks every value before it writes this file, and only root can change it.
CONFIG=$ROOT/etc/ps4-server/config
PS4_USER=ps4 PS4_LANGUAGE=auto PS4_SSH_KEY=''
# shellcheck source=/dev/null
[ ! -r "$CONFIG" ] || . "$CONFIG"

# "auto" is the language of the system, and English when it is neither.
if [ "$PS4_LANGUAGE" = auto ]; then
  case "$(sed -n 's/^LANG=//p' "$ROOT/etc/default/locale" 2>/dev/null | tr -d '"')" in
    es*) PS4_LANGUAGE=es ;;
    *) PS4_LANGUAGE=en ;;
  esac
fi

# say ENGLISH SPANISH
say() { if [ "$PS4_LANGUAGE" = es ]; then printf '%s\n' "$2"; else printf '%s\n' "$1"; fi; }

# What the disk guard did: locked, partial or unknown. "silent" is a guard that is installed and left
# no word: it did not finish, so every disk may be writable. "missing" is no guard at all.
guard_word() {
  if [ -s "$ROOT/run/ps4-server/disk-guard" ]; then cat "$ROOT/run/ps4-server/disk-guard"
  elif [ -e "$ROOT/usr/local/sbin/ps4-disk-guard" ]; then echo silent
  else echo missing; fi
}

# The address for the home network. Containers have addresses of their own.
home_address() { ip -4 -o addr show scope global 2>/dev/null | awk '$2 !~ /^(docker|br-|veth|podman|virbr|tailscale)/ {sub("/.*", "", $4); print $4; exit}'; }
