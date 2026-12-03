# Build with an approved digest-pinned JDK 21 Linux base containing /bin/sh,
# /bin/sleep, readlink, sha256sum and java. No runtime downloads.
ARG DEBUG_BASE_IMAGE
FROM ${DEBUG_BASE_IMAGE}
ARG ARTHAS_VERSION=4.3.4
ARG ARTHAS_ARCHIVE_SHA256
COPY arthas-bin.zip /tmp/arthas-bin.zip
RUN test -n "$ARTHAS_ARCHIVE_SHA256" &&     echo "$ARTHAS_ARCHIVE_SHA256  /tmp/arthas-bin.zip" | sha256sum -c - &&     mkdir -p /opt/arthas &&     cd /opt/arthas && jar xf /tmp/arthas-bin.zip &&     test -f arthas-boot.jar && test -f arthas-agent.jar &&     test -f arthas-client.jar && rm /tmp/arthas-bin.zip
LABEL org.opencontainers.image.title="Kube-AIOps Arthas debug"       org.opencontainers.image.version="${ARTHAS_VERSION}"
COPY discover-jvm.sh /opt/kube-aiops/discover-jvm.sh
RUN chmod 0555 /opt/kube-aiops/discover-jvm.sh
USER 65532:65532
ENTRYPOINT ["/bin/sleep", "1800"]
