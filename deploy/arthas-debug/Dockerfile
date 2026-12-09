# syntax=docker/dockerfile:1
ARG DEBUG_BASE_IMAGE
FROM ${DEBUG_BASE_IMAGE}

ADD https://github.com/alibaba/arthas/releases/download/arthas-all-4.3.4/arthas-bin.zip /tmp/arthas-bin.zip

RUN set -eu; \
    echo "8a645a0663607b44d59c7126a4477cd172ca50bdcced865a00d34c22cef10693  /tmp/arthas-bin.zip" | sha256sum -c -; \
    for tool in java javac jar readlink awk tr cat sed timeout od mktemp; do \
        command -v "$tool" >/dev/null; \
    done; \
    mkdir -p /opt/arthas; \
    cd /opt/arthas; \
    jar xf /tmp/arthas-bin.zip; \
    for file in arthas-boot.jar arthas-core.jar arthas-agent.jar arthas-client.jar; do \
        test -f "$file"; \
    done; \
    rm /tmp/arthas-bin.zip

ADD https://raw.githubusercontent.com/alibaba/arthas/21cf2e9ba52b305290be7223b980ff504bb9cb5b/core/src/main/java/com/taobao/arthas/core/env/ArthasEnvironment.java /tmp/ArthasEnvironment.java
COPY secure/ /tmp/kube-aiops-build/
RUN echo "7712634b9bcded0df6e70c49dd8cc6430a51bdfadeaa61e129437594b766c726  /tmp/ArthasEnvironment.java" | sha256sum -c - && \
    sh /tmp/kube-aiops-build/build.sh /tmp/ArthasEnvironment.java /tmp/kube-aiops-build && \
    rm -rf /tmp/ArthasEnvironment.java /tmp/kube-aiops-build

LABEL org.opencontainers.image.title="Kube-AIOps Arthas debug" \
      org.opencontainers.image.version="4.3.4"

COPY --chmod=0555 discover-jvm.sh debug-lifetime.sh secure-session.sh /opt/kube-aiops/

USER 65532:65532
ENTRYPOINT ["/opt/kube-aiops/debug-lifetime.sh"]
