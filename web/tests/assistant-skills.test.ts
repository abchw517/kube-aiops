import test from "node:test";
import assert from "node:assert/strict";
import {
  availableSkills,
  matchesIncidentSkill,
  recentTarget,
  routeQuestion,
  sameScope,
  shortTitle,
  skills,
  targetSkill,
  type AssistantAccess,
  type Conversation,
} from "../src/domain/assistant-skills.ts";

const admin: AssistantAccess = {
  wiki: true,
  chat: true,
  localReview: true,
  review: true,
  incidents: true,
  java: true,
  javaAudit: true,
  clusters: true,
  datasources: true,
  policies: true,
  admin: true,
  audit: true,
  catalog: true,
};
const conversation: Conversation = { mode: "Agent", scope: { cluster: "dev", namespace: "app" }, turns: [] };

test("the full catalogue has 31 skills and Chat is limited to knowledge", () => {
  const all = availableSkills(admin, "Agent");
  assert.equal(all.length, 31);
  for (const key of all) assert.equal(routeQuestion(skills[key][2], conversation), key);
  assert.deepEqual(availableSkills(admin, "Chat"), ["kb", "oom", "replica"]);
  assert.equal(routeQuestion("分析 Pod 日志", { ...conversation, mode: "Chat" }, "logs"), "ask");
});
test("administrative and JVM shortcuts reflect independent role grants", () => {
  const limited = {
    ...admin,
    admin: false,
    incidents: false,
    javaAudit: false,
    clusters: false,
    audit: false,
    catalog: false,
    datasources: false,
    policies: false,
  };
  const visible = availableSkills(limited, "Agent");
  assert.ok(visible.includes("instances"));
  for (const key of [
    "audit",
    "jlog",
    "rules",
    "access",
    "identity",
    "mcp",
    "holmes",
    "skills",
    "data",
    "strategy",
    "owner",
    "pod",
    "image",
    "metrics",
    "logs",
    "gw",
    "alerts",
    "topo",
    "rca",
  ] as const)
    assert.ok(!visible.includes(key));
  assert.equal(
    availableSkills({ ...limited, java: false }, "Agent").some((k) => skills[k][0] === 2),
    false,
  );
  assert.deepEqual(availableSkills({ ...limited, wiki: false }, "Chat"), []);
});
test("recent records retain identity and only the title is shortened", () => {
  const t = recentTarget(
    {
      id: "id",
      cluster: "dev",
      namespace: "app",
      source: "incident",
      origin: "manual",
      title: `重启\n${"x".repeat(250)}`,
      severity: "warning",
      time: 1,
    },
  );
  assert.equal(t.title, "重启");
  assert.equal(t.id, "id");
  assert.equal(targetSkill(t), "rca");
  assert.equal(routeQuestion("当前诊断下一步是什么？", { ...conversation, target: t }), "rca");
  assert.equal(routeQuestion("查看日志", { ...conversation, target: t }), "logs");
  assert.ok(shortTitle("x".repeat(500)).length <= 68);
});
test("cross-cluster and unspecified namespace results are excluded from namespace queries", () => {
  assert.ok(sameScope(conversation.scope, "dev", "app"));
  assert.ok(!sameScope(conversation.scope, "dev"));
  assert.ok(!sameScope(conversation.scope, "dev", "other"));
  assert.ok(!sameScope(conversation.scope, "test", "app"));
  assert.equal(routeQuestion("删除 Pod", conversation), "unsupported");
  assert.equal(routeQuestion("帮我重启这个服务", conversation, "alarm"), "unsupported");
  assert.equal(routeQuestion("镜像拉取怎么排查？", conversation), "ask");
  assert.equal(routeQuestion("排查 Pod 重启", conversation), "pod");
});

test("incident skills match affected objects without mixing unrelated failures", () => {
  assert.ok(matchesIncidentSkill("pod", "Pod", "调度失败"));
  assert.ok(!matchesIncidentSkill("pod", "Node", "节点未就绪"));
  assert.ok(matchesIncidentSkill("gw", "HTTPRoute", "后端不可用"));
  assert.ok(matchesIncidentSkill("image", "Deployment", "ErrImagePull"));
  assert.ok(!matchesIncidentSkill("image", "Deployment", "副本不足"));
});
