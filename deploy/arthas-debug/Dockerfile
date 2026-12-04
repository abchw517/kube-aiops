# syntax=docker/dockerfile:1.7
# Build with an approved digest-pinned JDK 21 Linux base containing /bin/sh,
# /bin/sleep, readlink, sha256sum and java. No runtime downloads.
ARG DEBUG_BASE_IMAGE
FROM ${DEBUG_BASE_IMAGE}
ARG DEBUG_BASE_IMAGE
ARG ARTHAS_VERSION=4.3.4
RUN case "$DEBUG_BASE_IMAGE" in *@sha256:*) digest="${DEBUG_BASE_IMAGE##*@sha256:}"; test "${#digest}" -eq 64; case "$digest" in *[!a-f0-9]*) exit 1 ;; esac ;; *) exit 1 ;; esac &&     command -v java >/dev/null && command -v jar >/dev/null &&     command -v readlink >/dev/null && command -v sha256sum >/dev/null &&     command -v awk >/dev/null && command -v tr >/dev/null && command -v cat >/dev/null && command -v sed >/dev/null
ADD --checksum=sha256:8a645a0663607b44d59c7126a4477cd172ca50bdcced865a00d34c22cef10693 https://github.com/alibaba/arthas/releases/download/arthas-all-4.3.4/arthas-bin.zip /tmp/arthas-bin.zip
RUN mkdir -p /opt/arthas &&     cd /opt/arthas && jar xf /tmp/arthas-bin.zip &&     test -f arthas-boot.jar && test -f arthas-core.jar &&     test -f arthas-agent.jar && test -f arthas-client.jar && rm /tmp/arthas-bin.zip
LABEL org.opencontainers.image.title="Kube-AIOps Arthas debug"       org.opencontainers.image.version="${ARTHAS_VERSION}"
COPY discover-jvm.sh debug-lifetime.sh /opt/kube-aiops/
RUN chmod 0555 /opt/kube-aiops/*.sh
USER 65532:65532
ENTRYPOINT ["/opt/kube-aiops/debug-lifetime.sh"]
