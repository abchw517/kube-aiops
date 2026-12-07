# syntax=docker/dockerfile:1
ARG DEBUG_BASE_IMAGE
FROM ${DEBUG_BASE_IMAGE}

ADD https://github.com/alibaba/arthas/releases/download/arthas-all-4.3.4/arthas-bin.zip /tmp/arthas-bin.zip

RUN set -eu; \
    for tool in java jar readlink awk tr cat sed; do \
        command -v "$tool" >/dev/null; \
    done; \
    mkdir -p /opt/arthas; \
    cd /opt/arthas; \
    jar xf /tmp/arthas-bin.zip; \
    for file in arthas-boot.jar arthas-core.jar arthas-agent.jar arthas-client.jar; do \
        test -f "$file"; \
    done; \
    rm /tmp/arthas-bin.zip

LABEL org.opencontainers.image.title="Kube-AIOps Arthas debug" \
      org.opencontainers.image.version="4.3.4"

COPY --chmod=0555 discover-jvm.sh debug-lifetime.sh /opt/kube-aiops/

USER 65532:65532
ENTRYPOINT ["/opt/kube-aiops/debug-lifetime.sh"]
