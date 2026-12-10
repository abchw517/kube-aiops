#!/bin/sh
set -eu
umask 077

root=/tmp/kube-aiops-secure
password=$root/password
case "${1:-}" in
  capability)
    [ -r /opt/arthas/arthas-secure-agent.jar ] && printf '%s\n' kube-aiops-secure-arthas-v1
    ;;
  attach)
    [ "$#" -eq 4 ] || exit 2
    mkdir "$root"
    od -An -N32 -tx1 /dev/urandom | tr -d ' \n' > "$password"
    timeout 45 java -cp /opt/arthas/arthas-core.jar:/opt/kube-aiops       io.kubeaiops.arthas.KubeAIOpsAttach "$2" "$3" "$4" >/dev/null 2>&1
    ;;
  command)
    [ "$#" -eq 4 ] && [ -s "$password" ] || exit 2
    case "$2" in 3[0-9][0-9][0-9][0-9]) ;; *) exit 2 ;; esac
    case "$3" in [1-9]|[12][0-9]|30) ;; 120) case "$4" in "heapdump "*) ;; *) exit 2 ;; esac ;; *) exit 2 ;; esac
    work=$(mktemp -d "$root/command.XXXXXXXX")
    trap 'rm -rf "$work"' EXIT
    { printf 'auth --username kube-aiops '; cat "$password"; printf '\n%s\n' "$4"; } > "$work/batch"
    # Stop closes the transport. Verify completion via the owning port in the API.
    result=0
    timeout "$(($3 + 1))" java -Xint -jar /opt/arthas/arthas-client.jar -f "$work/batch" \
      --execution-timeout "$(($3 * 1000))" 127.0.0.1 "$2" > "$work/result" 2>&1 || result=$?
    # Raw output can echo the auth command. Keep the secret out of process arguments and API results.
    awk 'NR==FNR {secret=$0; next} /Authentication result: true/ {ready=1; next} ready {gsub(secret,"[REDACTED]"); print}' "$password" "$work/result"
    [ "$result" -eq 0 ] && awk '/Authentication result: true/ {ok=1} END {exit !ok}' "$work/result"
    ;;
  *) exit 2 ;;
esac
