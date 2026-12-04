#!/bin/sh
# Read-only discovery scoped to the exact target container ID and effective UID.
# Never emit command lines, environment or file contents.
set -eu
LC_ALL=C
export LC_ALL

expected_container_id=${1:-}
expected_uid=${2:-}
case "$expected_container_id" in
    *://*) runtime_id=${expected_container_id#*://} ;;
    *) exit 2 ;;
esac
case "$runtime_id" in
    ''|*[!A-Fa-f0-9]*) exit 2 ;;
esac
[ "${#runtime_id}" -ge 12 ] || exit 2
case "$expected_uid" in
    ''|*[!0-9]*) exit 2 ;;
esac
runtime_id=$(printf '%s' "$runtime_id" | tr 'A-F' 'a-f')

count=0
cgroup_unavailable=0
uid_mismatch=0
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

    cgroup=$(awk -F: 'END {print $3}' "$proc/cgroup" 2>/dev/null) || continue
    case "$cgroup" in
        *"$runtime_id"*) ;;
        *)
            [ "$cgroup" = "/" ] && cgroup_unavailable=1
            continue
            ;;
    esac
    effective_uid=$(awk '$1 == "Uid:" {print $3; exit}' "$proc/status" 2>/dev/null) || continue
    if [ "$effective_uid" != "$expected_uid" ]; then
        uid_mismatch=1
        continue
    fi

    stat_rest=$(sed 's/^.*) //' "$proc/stat" 2>/dev/null) || continue
    start_time=$(printf '%s\n' "$stat_rest" | awk '{print $20}')
    case "$start_time" in
        ''|*[!0-9]*) continue ;;
    esac
    printf '%s\t%s\t%s\t%s\n' "$pid" "$pidns" "$mntns" "$start_time"
    count=$((count + 1))
    if [ "$count" -ge 100 ]; then
        exit 3
    fi
done

# Fail closed if cgroup namespace isolation hides the container ID, or if
# the target container's Java process runs under a different effective UID.
[ "$count" -gt 0 ] && exit 0
[ "$cgroup_unavailable" -eq 1 ] && exit 4
[ "$uid_mismatch" -eq 1 ] && exit 5
exit 0
