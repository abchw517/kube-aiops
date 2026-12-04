import assert from "node:assert/strict";
import test from "node:test";

import { renderJavaRuntimePage } from "../src/views/diagnosis/java-runtime.ts";

test("Java runtime page explains read-only discovery and empty state", () => {
  const html = renderJavaRuntimePage({ cluster: "local", namespace: "", limit: 50 });
  assert.match(html, /发现授权范围内的 Java Pod 与容器/);
  assert.match(html, /选择诊断范围/);
  assert.match(html, /data-java-runtime-filter/);
});

test("Java runtime page renders candidate identity and escapes API values", () => {
  const html = renderJavaRuntimePage({
    cluster: "prod",
    namespace: "orders",
    limit: 20,
    result: {
      cluster: "prod",
      namespace: "orders",
      limit: 20,
      continueToken: "cursor",
      items: [{
        cluster: "prod",
        namespace: "orders",
        pod: "<img src=x onerror=alert(1)>",
        podUid: "pod-uid",
        container: "app",
        containerId: "containerd://abc",
        image: "registry.example/temurin:21",
        node: "worker-01",
        phase: "Running",
        ready: true,
        restartCount: 2,
        ownerKind: "ReplicaSet",
        ownerName: "orders-rs",
        detection: "image",
        startedAt: "2026-12-03T08:00:00Z",
      }],
    },
  });
  assert.match(html, /Java 镜像特征/);
  assert.match(html, /containerd:\/\/abc/);
  assert.match(html, /data-java-runtime-next/);
  assert.doesNotMatch(html, /<img src=x onerror=alert\(1\)>/);
  assert.match(html, /&lt;img src=x onerror=alert\(1\)&gt;/);
});

test("Java runtime page hides create and session history when the server has not granted them", () => {
  const html = renderJavaRuntimePage({
    cluster: "local",
    namespace: "orders",
    limit: 50,
    result: { cluster: "local", namespace: "orders", limit: 50, items: [] },
  });
  assert.doesNotMatch(html, /data-java-session-create|data-java-sessions/);
  assert.match(html, /没有发现 Java 容器/);
});
