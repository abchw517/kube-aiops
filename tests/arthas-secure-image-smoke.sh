#!/bin/sh
# Run inside a fresh rebuilt Arthas debug image. Uses only its own disposable JVM.
set -eu
umask 077
work=$(mktemp -d)
pid=
cleanup() {
    if [ -n "$pid" ]; then
        kill "$pid" 2>/dev/null || true
    fi
    rm -rf "$work"
}
trap cleanup EXIT

cat > "$work/SmokeTarget.java" <<'JAVA'
class SmokeTarget {
    public static void main(String[] args) throws Exception {
        Thread.sleep(90000);
    }
}
JAVA
javac "$work/SmokeTarget.java"
java -XX:+StartAttachListener -cp "$work" SmokeTarget > "$work/target.log" 2>&1 &
pid=$!
attempt=0
while [ ! -S "/tmp/.java_pid$pid" ]; do
    [ "$attempt" -lt 10 ] || { echo "HotSpot attach socket unavailable" >&2; exit 1; }
    sleep 1
    attempt=$((attempt + 1))
done

secure=/opt/kube-aiops/secure-session.sh
[ "$("$secure" capability)" = kube-aiops-secure-arthas-v1 ]
deadline=$(($(date +%s%3N) + 20000))
"$secure" attach "$pid" 36581 "$deadline"
"$secure" command 36581 5 session > "$work/session"
grep -Eq "JAVA_PID[[:space:]]+$pid([^0-9]|$)" "$work/session"
if grep -Fq -f /tmp/kube-aiops-secure/password "$work/session"; then
    echo "Arthas output contained a session credential" >&2
    exit 1
fi
timeout 5 java -Xint -jar /opt/arthas/arthas-client.jar -c session --execution-timeout 3000 \
    127.0.0.1 36581 > "$work/anonymous"
grep -q 'command not permitted' "$work/anonymous"
if grep -q 'JAVA_PID' "$work/anonymous"; then
    echo "Anonymous command returned target JVM identity" >&2
    exit 1
fi

attempt=0
while [ "$(/opt/kube-aiops/debug-lifetime.sh listener 8EE5)" = present ]; do
    [ "$attempt" -lt 25 ] || { echo "Arthas listener did not expire" >&2; exit 1; }
    sleep 1
    attempt=$((attempt + 1))
done
[ "$(date +%s%3N)" -ge "$deadline" ]
kill -0 "$pid"
echo "Authenticated Attach, anonymous rejection and independent expiry verified"
