#!/usr/bin/env python3
"""Scan repository RBAC roles and bindings against the Phase 1.1 baseline."""

from __future__ import annotations

import pathlib
import sys

import yaml


FORBIDDEN_VERBS = {
    "bind",
    "create",
    "delete",
    "deletecollection",
    "escalate",
    "impersonate",
    "patch",
    "update",
}
FORBIDDEN_RESOURCES = {"pods/log", "secrets", "serviceaccounts/token"}
ENGINE_READER = ("Role", "kube-aiops-finding-ai-engine-reader", "k8sgpt-operator-system")
JAVA_RUNTIME_ROLE = ("Role", "kube-aiops-java-runtime", "java-runtime-lab")
JAVA_RUNTIME_RULES = [
    {"apiGroups": [""], "resources": ["pods"], "verbs": ["get"]},
    {"apiGroups": [""], "resources": ["pods/ephemeralcontainers"], "verbs": ["patch"]},
    {"apiGroups": [""], "resources": ["pods/exec"], "verbs": ["get", "create"]},
]
JAVA_RUNTIME_SUBJECT = {
    "kind": "ServiceAccount",
    "name": "kube-aiops-java-runtime",
    "namespace": "kube-aiops-system",
}
ROLE_KINDS = {"Role", "ClusterRole"}
BINDING_KINDS = {"RoleBinding", "ClusterRoleBinding"}
FORBIDDEN_SUBJECT_GROUPS = {
    "system:authenticated",
    "system:masters",
    "system:unauthenticated",
}


def iter_yaml_documents(root: pathlib.Path):
    for path in sorted(root.rglob("*")):
        if not path.is_file() or path.suffix not in {".yaml", ".yml"}:
            continue
        if ".git" in path.parts:
            continue
        with path.open(encoding="utf-8") as stream:
            for index, document in enumerate(yaml.safe_load_all(stream), start=1):
                if isinstance(document, dict):
                    yield path, index, document


def resource_key(document: dict) -> tuple[str, str, str]:
    metadata = document.get("metadata") or {}
    namespace = metadata.get("namespace", "") if document.get("kind") == "Role" else ""
    return document.get("kind", ""), metadata.get("name", ""), namespace


def scan(root: pathlib.Path) -> tuple[list[str], int, int]:
    errors: list[str] = []
    roles = 0
    bindings = 0
    documents = list(iter_yaml_documents(root))
    defined_roles = {
        resource_key(document)
        for _, _, document in documents
        if document.get("kind") in ROLE_KINDS
    }

    for path, document_index, document in documents:
        kind = document.get("kind")
        if kind not in ROLE_KINDS | BINDING_KINDS:
            continue
        name = document.get("metadata", {}).get("name", "<unnamed>")
        prefix = f"{path}:doc[{document_index}] {kind}/{name}"

        if kind in ROLE_KINDS:
            roles += 1
            java_runtime = resource_key(document) == JAVA_RUNTIME_ROLE
            if java_runtime and document.get("rules") != JAVA_RUNTIME_RULES:
                errors.append(f"{prefix} Java 调试 Role 必须与专用试点规则完全匹配")
            for rule_index, rule in enumerate(document.get("rules") or [], start=1):
                verbs = set(rule.get("verbs") or [])
                resources = set(rule.get("resources") or [])
                api_groups = set(rule.get("apiGroups") or [])
                if "*" in verbs:
                    errors.append(f"{prefix} rule[{rule_index}] verbs 包含 *")
                if "*" in resources:
                    errors.append(f"{prefix} rule[{rule_index}] resources 包含 *")
                if "*" in api_groups:
                    errors.append(f"{prefix} rule[{rule_index}] apiGroups 包含 *")
                if rule.get("nonResourceURLs"):
                    errors.append(f"{prefix} rule[{rule_index}] 不允许 nonResourceURLs")
                bad_verbs = verbs & FORBIDDEN_VERBS
                if java_runtime and rule in JAVA_RUNTIME_RULES:
                    bad_verbs.clear()
                if bad_verbs:
                    errors.append(
                        f"{prefix} rule[{rule_index}] 包含禁止 verbs: {sorted(bad_verbs)}"
                    )
                bad_resources = resources & FORBIDDEN_RESOURCES
                if (resource_key(document) == ENGINE_READER and resources == {"secrets"}
                        and verbs == {"get"} and api_groups == {""}
                        and rule.get("resourceNames") == ["k8sgpt-openai-secret"]):
                    bad_resources.discard("secrets")
                if bad_resources:
                    errors.append(
                        f"{prefix} rule[{rule_index}] 包含禁止 resources: "
                        f"{sorted(bad_resources)}"
                    )
            continue

        bindings += 1
        role_ref = document.get("roleRef") or {}
        ref_kind = role_ref.get("kind", "")
        ref_name = role_ref.get("name", "")
        binding_namespace = (document.get("metadata") or {}).get("namespace", "")
        if kind == "ClusterRoleBinding":
            expected_key = ("ClusterRole", ref_name, "")
            if ref_kind != "ClusterRole":
                errors.append(f"{prefix} roleRef.kind 必须是 ClusterRole")
            elif expected_key not in defined_roles:
                errors.append(f"{prefix} roleRef 未引用仓库内受检 ClusterRole: {ref_name}")
        elif ref_kind == "Role":
            if ("Role", ref_name, binding_namespace) not in defined_roles:
                errors.append(f"{prefix} roleRef 未引用同 Namespace 的受检 Role: {ref_name}")
        elif ref_kind == "ClusterRole":
            if ("ClusterRole", ref_name, "") not in defined_roles:
                errors.append(f"{prefix} roleRef 未引用仓库内受检 ClusterRole: {ref_name}")
        else:
            errors.append(f"{prefix} roleRef.kind 非法: {ref_kind or '<empty>'}")

        subjects = document.get("subjects") or []
        if ((ref_kind, ref_name, binding_namespace) == ENGINE_READER
                and subjects != [{"kind": "ServiceAccount", "name": "kube-aiops-api", "namespace": "kube-aiops-system"}]):
            errors.append(f"{prefix} Engine Secret 只允许授予 kube-aiops-api ServiceAccount")
        if (ref_kind, ref_name, binding_namespace) == JAVA_RUNTIME_ROLE and (
                kind != "RoleBinding" or subjects != [JAVA_RUNTIME_SUBJECT]):
            errors.append(f"{prefix} Java 调试 Role 只允许授予专用 kube-aiops-java-runtime ServiceAccount")
        if not subjects:
            errors.append(f"{prefix} subjects 不能为空")
        for subject_index, subject in enumerate(subjects, start=1):
            subject_kind = subject.get("kind", "")
            subject_name = subject.get("name", "")
            if subject_kind != "ServiceAccount":
                errors.append(
                    f"{prefix} subject[{subject_index}] 只允许 ServiceAccount，"
                    f"实际为 {subject_kind or '<empty>'}/{subject_name or '<empty>'}"
                )
            if subject_kind == "Group" and subject_name in FORBIDDEN_SUBJECT_GROUPS:
                errors.append(f"{prefix} subject[{subject_index}] 禁止宽泛 Group: {subject_name}")
            if subject_kind == "ServiceAccount":
                namespace = subject.get("namespace") or binding_namespace
                if not subject_name or not namespace:
                    errors.append(
                        f"{prefix} subject[{subject_index}] ServiceAccount 必须包含 name/namespace"
                    )

    return errors, roles, bindings


def main() -> int:
    root = pathlib.Path(sys.argv[1]) if len(sys.argv) > 1 else pathlib.Path(".")
    errors, roles, bindings = scan(root)

    if roles == 0:
        errors.append("仓库中未发现任何 Role/ClusterRole")
    if errors:
        for error in errors:
            print(f"[preflight][ERROR] {error}", file=sys.stderr)
        return 1

    print(
        f"[preflight] RBAC 安全基线通过: 扫描 {roles} 个 Role/ClusterRole，"
        f"{bindings} 个 RoleBinding/ClusterRoleBinding"
    )
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
