#!/bin/sh
# env-file.sh — privileged read/write adapter for Touch Grass env targets
# the touchgrass user cannot access directly. Grant it per file in sudoers
# with the exact path as an argument, for example:
#   touchgrass ALL=(root) NOPASSWD: /opt/touchgrass/scripts/env-file.sh read /srv/app/.env, \
#     /opt/touchgrass/scripts/env-file.sh write /srv/app/.env
# read PATH   print the file.
# write PATH  install stdin atomically beside PATH. An existing file keeps its
#             owner, group and mode and is copied to PATH.bak first; a new file
#             is root-owned 0600. Empty input is refused so a bad render can
#             never blank the file.
# Install: sudo install -o root -g root -m 0755 env-file.sh /opt/touchgrass/scripts/
set -eu
umask 077

op=${1:-}
path=${2:-}

case "$path" in
  /*) ;;
  *) echo "usage: env-file.sh read|write ABSOLUTE_PATH" >&2; exit 64 ;;
esac

case "$op" in
  read) exec cat -- "$path" ;;
  write)
    dir=$(dirname -- "$path")
    tmp=$(mktemp "$dir/.touchgrass-env.XXXXXX")
    trap 'rm -f "$tmp"' EXIT
    cat > "$tmp"
    if [ ! -s "$tmp" ]; then
      echo "refusing to write an empty env file" >&2
      exit 65
    fi
    if [ -e "$path" ]; then
      chown --reference="$path" "$tmp"
      chmod --reference="$path" "$tmp"
      cp -p -- "$path" "$path.bak"
    fi
    mv -f -- "$tmp" "$path"
    trap - EXIT
    ;;
  *) echo "usage: env-file.sh read|write ABSOLUTE_PATH" >&2; exit 64 ;;
esac
