import assert from "node:assert/strict";
import test from "node:test";

import { javaRuntimePaths, javaRuntimeView, javaWorkbenchLink } from "../src/domain/diagnostic-routes.ts";
import { renderJavaRuntimePage } from "../src/views/diagnosis/java-runtime.ts";

test("Java runtime page explains read-only discovery and empty state", () => {
  const html = renderJavaRuntimePage({ cluster: "local", namespace: "", limit: 50 });
  assert.match(html, /只执行只读查询/);
  assert.match(html, /选择诊断范围后查询/);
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
      sessionCreate: false,
      executionReason: "EXECUTION_IMAGE_AUTHENTICATION_REQUIRED",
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
        detection: "label",
        startedAt: "2026-12-03T08:00:00Z",
      }],
    },
  });
  assert.match(html, /Pod 标签 language_type=java/);
  assert.match(html, /containerd:\/\/abc/);
  assert.match(html, /data-java-runtime-next/);
  assert.match(html, /当前生效的 Arthas 镜像未登记会话鉴权与到期清理能力/);
  assert.doesNotMatch(html, /data-java-session-create/);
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

test("Java runtime preserves existing scoped and alert session links", () => {
  const id = "a".repeat(32);
  assert.equal(javaRuntimeView("#/diagnostics/java-runtime"), "overview");
  assert.equal(javaRuntimeView("#/diagnostics/java-runtime?cluster=prod&namespace=orders"), "instances");
  assert.equal(javaRuntimeView(`#/diagnostics/java-runtime?cluster=prod&namespace=orders&session=${id}`), "workbench");
  assert.equal(javaRuntimeView(javaWorkbenchLink(id)), "workbench");
  assert.equal(javaRuntimeView(javaRuntimePaths.history), "history");
  assert.equal(javaRuntimeView(`${javaRuntimePaths.overview}?namespace=orders`), "overview");
  assert.equal(javaRuntimeView("#/diagnostics/java-runtime/other"), undefined);
});

test("task history and workbench can render independently of JVM discovery", () => {
  const page = { cluster: "local", namespace: "", limit: 50 };
  assert.match(renderJavaRuntimePage({ ...page, view: "history", tasks: [] }), /暂无诊断任务/);
  assert.doesNotMatch(renderJavaRuntimePage({ ...page, view: "history" }), /data-java-runtime-filter/);
  assert.match(renderJavaRuntimePage({ ...page, view: "workbench", session: "a".repeat(32) }), /data-session-detail/);
  assert.doesNotMatch(renderJavaRuntimePage({ ...page, view: "workbench", session: "a".repeat(32) }), /data-session-confirm/);
  assert.match(renderJavaRuntimePage({ ...page, view: "workbench" }), /会话链接格式无效/);
});

test("Java runtime shows target and permission constraints", () => {
  const item = {
    cluster: "local", namespace: "orders", pod: "orders-1", podUid: "pod-uid",
    container: "app", containerId: "containerd://abc", phase: "Running",
    ready: true, restartCount: 0, detection: "label" as const,
  };
  const result = { cluster: "local", namespace: "orders", limit: 20, sessionCreate: true };
  const blocked = renderJavaRuntimePage({
    ...result, result: { ...result, items: [{ ...item, attachBlocker: "RUN_AS_USER_REQUIRED" }] },
  });
  assert.match(blocked, /显式配置 runAsUser/);
  assert.doesNotMatch(blocked, /data-java-session-create=/);
  const readOnly = renderJavaRuntimePage({
    ...result, namespaces: ["orders"],
    result: { ...result, items: [item], sessionCreate: false, executionReason: "SESSION_PERMISSION_REQUIRED" },
  });
  assert.doesNotMatch(readOnly, /data-java-session-create=|诊断审批/);
  assert.match(readOnly, /仅显示已归属且获授权的命名空间/);
  assert.match(readOnly, /<option value="orders" selected>/);

});
