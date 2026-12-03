#!/bin/sh
# Read-only discovery. Never emit command lines, environment or file contents.
# A candidate is not an authorized target; the executor must verify its identity.
set -eu
LC_ALL=C
export LC_ALL
count=0
for proc in /proc/[0-9]*; do
    [ -d "$proc" ] || continue
    pid=${proc##*/}
    exe=$(readlink "$proc/exe" 2>/dev/null) || continue
    case "$exe" in
        */java|*/java\ \(deleted\)) ;;
        *) continue ;;
    esac
    pidns=$(readlink "$proc/ns/pid" 2>/dev/null) || continue
    mntns=$(readlink "$proc/ns/mnt" 2>/dev/null) || continue
    case "$pidns" in pid:\[*\]) ;; *) continue ;; esac
    case "$mntns" in mnt:\[*\]) ;; *) continue ;; esac
    printf '%s\t%s\t%s\n' "$pid" "$pidns" "$mntns"
    count=$((count + 1))
    if [ "$count" -ge 100 ]; then
        exit 3
    fi
done
