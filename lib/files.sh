# shellcheck shell=bash disable=SC2013 # no path here has spaces: lib/config.sh and the lists of files do not allow them
# How install.sh puts files in the system and takes them away again. Nothing here knows about any part.
#
# Under /var/lib/ps4-server:
#   installed/PART     what PART put in the system: "file HASH PATH", and "folder - PATH" if it had to create it
#   originals/PATH     the file that was at PATH before. It goes back when the part is removed
#   changed/PATH       a file of ours that somebody edited, copied here before it is replaced or removed
#   before/NAME        how a service or an account was before, to leave it the same

STATE=$ROOT/var/lib/ps4-server

hash_of() { sha256sum "$1" | cut -d ' ' -f 1; }
is_installed() { [ -e "$STATE/installed/$1" ]; }
recorded() { awk -v path="$2" '$1 == "file" && $3 == path {print $2}' "$STATE/installed/$1" 2>/dev/null; }
exists() { [ -e "$1" ] || [ -L "$1" ]; }

record() {   # PART KIND HASH PATH: replaces the line of the same path
  local list=$STATE/installed/$1
  touch "$list" && awk -v path="$4" '$3 != path' "$list" >"$list.new" && echo "$2 $3 $4" >>"$list.new" && mv "$list.new" "$list"
}
unrecord() { awk -v path="$2" '$3 != path' "$STATE/installed/$1" >"$STATE/installed/$1.new" && mv "$STATE/installed/$1.new" "$STATE/installed/$1"; }

keep_copy() {   # originals|changed PATH: complete or not at all, also after a power cut
  local copy=$STATE/$1$2
  mkdir -p "${copy%/*}" || return
  if ! cp -a "$ROOT$2" "$copy.new" || ! mv -f "$copy.new" "$copy"; then rm -f "$copy.new"; return 1; fi
}

remember() { [ -e "$STATE/before/$1" ] || { mkdir -p "$STATE/before" && echo "$2" >"$STATE/before/$1"; }; }
recall() { cat "$STATE/before/$1" 2>/dev/null; rm -f "$STATE/before/$1"; }

# A file of sysctl.d also changes the kernel that is running, and taking the file away does not change it back.
# So what each of its values was is noted before.
remember_kernel() {   # PART SYSCTL_FILE
  local key path was=''
  while read -r key _; do
    path=$ROOT/proc/sys/${key//.//}
    case $key in '' | '#'*) ;; *) [ ! -e "$path" ] || was+="$key $(cat "$path")"$'\n' ;; esac
  done <"$HERE/$2"
  remember "kernel-$1" "$was"
}
recall_kernel() {   # PART
  local key was path
  recall "kernel-$1" | while read -r key was; do
    path=$ROOT/proc/sys/${key//.//}
    [ -z "$key" ] || { echo "$was" >"$path"; } 2>/dev/null || echo "   $key could not go back to $was. It will at the next start"
  done
}

# Files that end in .in have a few @WORDS@ for the settings. "make:NAME" runs the function NAME.
render() {   # SOURCE
  case $1 in
    make:*) "${1#make:}" ;;
    *.in) sed -e "s|@USER@|$PS4_USER|g" -e "s|@UID@|$USER_ID|g" -e "s|@HOME@|$USER_HOME|g" \
      -e "s|@SHARE_DIR@|$PS4_SHARE_DIR|g" -e "s|@PROJECTS_DIR@|$PS4_PROJECTS_DIR|g" "$HERE/$1" ;;
    *) cat "$HERE/$1" ;;
  esac
}

make_folders() {   # PART FOLDER
  [ ! -d "$ROOT$2" ] || return 0
  make_folders "$1" "${2%/*}" && mkdir "$ROOT$2" && chmod 755 "$ROOT$2" && record "$1" folder - "$2"
}

# In this order, a cut at any point leaves something that can be repeated or removed.
place() {   # PART MODE SOURCE PATH
  local part=$1 mode=$2 path=$4 target=$ROOT$4 new known
  new=$WORK/new
  render "$3" >"$new" || { echo "$path could not be prepared from $3" >&2; return 1; }
  known=$(recorded "$part" "$path")
  if exists "$target"; then
    if [ -z "$known" ]; then keep_copy originals "$path" || return
    elif [ "$known" != "$(hash_of "$target")" ] && ! cmp -s "$new" "$target"; then
      keep_copy changed "$path" || return
      echo "   $path had been edited. Your version is in $STATE/changed$path"
    fi
  fi
  make_folders "$part" "${path%/*}" && record "$part" file "$(hash_of "$new")" "$path" || return
  # The disk can be full.
  if ! install -m "$mode" "$new" "$target.new" || ! mv -f "$target.new" "$target"; then rm -f "$target.new"; return 1; fi
}

take_back() {   # PART PATH
  local target=$ROOT$2 original=$STATE/originals$2
  rm -f "$target.new"   # of a power cut
  if exists "$target"; then
    if [ -L "$target" ] || [ "$(recorded "$1" "$2")" != "$(hash_of "$target")" ]; then
      keep_copy changed "$2" || return
      echo "   $2 had been edited. Your version is in $STATE/changed$2"
    fi
    rm -f "$target" || return
  fi
  if exists "$original"; then mv "$original" "$target" || return; echo "   $2 is again the one from before"; fi
  unrecord "$1" "$2"
}

place_files() {   # PART: reads "MODE SOURCE PATH" lines. What an older version put and this one does not have goes away.
  local part=$1 mode source path wanted=' '
  mkdir -p "$STATE/installed" && touch "$STATE/installed/$part" || return
  while read -r mode source path; do
    [ -n "$mode" ] || continue
    place "$part" "$mode" "$source" "$path" || return
    wanted="$wanted$path "
  done
  for path in $(awk '$1 == "file" {print $3}' "$STATE/installed/$part"); do
    case $wanted in *" $path "*) ;; *) take_back "$part" "$path" || return ;; esac
  done
}

take_back_files() {   # PART
  local path
  for path in $(awk '$1 == "file" {print $3}' "$STATE/installed/$1"); do take_back "$1" "$path" || return; done
  # The deepest first. A folder with something else in it stays.
  for path in $(awk '$1 == "folder" {print $3}' "$STATE/installed/$1" | sort -r); do rmdir "$ROOT$path" 2>/dev/null; done
  rm -f "$STATE/installed/$1"
}
