#!/bin/sh
set -eu

marker=/tmp/kube-aiops-debug-exit
case "${1:-wait}" in
    wait)
        # Longer than the maximum session TTL so cleanup can still exec at expiry.
        tick=0
        while [ "$tick" -lt 960 ]; do
            [ ! -e "$marker" ] || exit 0
            sleep 2
            tick=$((tick + 1))
        done
        ;;
    exit)
        : > "$marker"
        ;;
    listener)
        port="${2:-}"
        case "$port" in
            [0-9A-F][0-9A-F][0-9A-F][0-9A-F]) ;;
            *) exit 2 ;;
        esac
        set -- /proc/net/tcp
        if [ -e /proc/net/tcp6 ]; then
            set -- "$@" /proc/net/tcp6
        fi
        awk -v port="$port" '$2 ~ (":" port "$") && $4 == "0A" {found = 1}
            END {if (found) print "present"; else print "absent"}' "$@"
        ;;
    *) exit 2 ;;
esac
