#!/bin/sh
set -eu
# Compile against the exact, packaged Arthas dependencies to preserve its shaded class loader.
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
sed '
  /public class ArthasEnvironment implements Environment {/a\
    private static volatile boolean kubeAIOpsIsolated;\
    public static void isolateKubeAIOpsSession() { kubeAIOpsIsolated = true; }
  /public Map<String, Object> getSystemProperties() {/a\
        if (kubeAIOpsIsolated) return java.util.Collections.emptyMap();
  /public Map<String, Object> getSystemEnvironment() {/a\
        if (kubeAIOpsIsolated) return java.util.Collections.emptyMap();
' "$1" > "$work/ArthasEnvironment.java"
grep -q 'void isolateKubeAIOpsSession' "$work/ArthasEnvironment.java"
[ "$(grep -c 'return java.util.Collections.emptyMap' "$work/ArthasEnvironment.java")" -eq 2 ]
javac --release 8 -cp /opt/arthas/arthas-core.jar:/opt/arthas/arthas-agent.jar -d "$work" \
  "$work/ArthasEnvironment.java" "$2/KubeAIOpsAgent.java" "$2/KubeAIOpsAttach.java" "$2/KubeAIOpsHeapFile.java"
jar uf /opt/arthas/arthas-core.jar -C "$work" com/taobao/arthas/core/env/ArthasEnvironment.class
mkdir "$work/agent"
(cd "$work/agent" && jar xf /opt/arthas/arthas-agent.jar && rm -f META-INF/MANIFEST.MF)
cat > "$work/manifest" <<'MANIFEST'
Manifest-Version: 1.0
Agent-Class: io.kubeaiops.arthas.KubeAIOpsAgent
Can-Redefine-Classes: true
Can-Retransform-Classes: true
Can-Set-Native-Method-Prefix: true
MANIFEST
jar cfm /opt/arthas/arthas-secure-agent.jar "$work/manifest" -C "$work/agent" . \
  -C "$work" io/kubeaiops/arthas/KubeAIOpsAgent.class -C "$work" "io/kubeaiops/arthas/KubeAIOpsAgent\$1.class"
mkdir -p /opt/kube-aiops/io/kubeaiops/arthas
cp "$work/io/kubeaiops/arthas/KubeAIOpsAttach.class" "$work/io/kubeaiops/arthas/KubeAIOpsHeapFile.class" /opt/kube-aiops/io/kubeaiops/arthas/
