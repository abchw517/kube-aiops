#!/usr/bin/env python3
"""Regression tests for retired dependencies and repository RBAC linting."""

from __future__ import annotations

import json
import os
import pathlib
import re
import subprocess
import sys
import tempfile

import yaml


ROOT = pathlib.Path(__file__).resolve().parent.parent


def run_rbac_lint(documents: list[dict]) -> subprocess.CompletedProcess[str]:
    with tempfile.TemporaryDirectory(prefix="kube-aiops-rbac-test.") as directory:
        fixture = pathlib.Path(directory) / "rbac.yaml"
        fixture.write_text(yaml.safe_dump_all(documents), encoding="utf-8")
        return subprocess.run(
            [sys.executable, str(ROOT / "scripts" / "rbac_lint.py"), directory],
            text=True,
            capture_output=True,
            check=False,
        )


def readonly_role() -> dict:
    return {
        "apiVersion": "rbac.authorization.k8s.io/v1",
        "kind": "ClusterRole",
        "metadata": {"name": "reader"},
        "rules": [
            {"apiGroups": [""], "resources": ["pods"], "verbs": ["get"]}
        ],
    }


def test_rbac_lint_accepts_scoped_service_account_binding() -> None:
    binding = {
        "apiVersion": "rbac.authorization.k8s.io/v1",
        "kind": "ClusterRoleBinding",
        "metadata": {"name": "reader"},
        "roleRef": {
            "apiGroup": "rbac.authorization.k8s.io",
            "kind": "ClusterRole",
            "name": "reader",
        },
        "subjects": [
            {"kind": "ServiceAccount", "name": "reader", "namespace": "safe"}
        ],
    }
    completed = run_rbac_lint([readonly_role(), binding])
    assert completed.returncode == 0, completed.stderr


def test_rbac_lint_requires_exact_java_runtime_role_and_service_account() -> None:
    path = ROOT / "deploy/examples/java-runtime/runtime-rbac.yaml"

    def fixture() -> tuple[dict, dict]:
        _, role, binding, *_ = yaml.safe_load_all(path.read_text())
        return role, binding

    role, binding = fixture()
    completed = run_rbac_lint([role, binding])
    assert completed.returncode == 0, completed.stderr

    role, binding = fixture()
    role["rules"][2]["resources"] += ["pods/attach"]
    completed = run_rbac_lint([role, binding])
    assert completed.returncode != 0
    assert "专用试点规则" in completed.stderr
    assert "包含禁止 verbs" in completed.stderr

    role, binding = fixture()
    binding["subjects"][0]["name"] = "kube-aiops-api"
    completed = run_rbac_lint([role, binding])
    assert completed.returncode != 0
    assert "只允许授予专用" in completed.stderr

    role, binding = fixture()
    role["metadata"]["namespace"] = "other"
    binding["metadata"]["namespace"] = "other"
    completed = run_rbac_lint([role, binding])
    assert completed.returncode != 0
    assert "包含禁止 verbs" in completed.stderr


def test_rbac_lint_rejects_external_admin_and_broad_group() -> None:
    binding = {
        "apiVersion": "rbac.authorization.k8s.io/v1",
        "kind": "ClusterRoleBinding",
        "metadata": {"name": "unsafe"},
        "roleRef": {
            "apiGroup": "rbac.authorization.k8s.io",
            "kind": "ClusterRole",
            "name": "cluster-admin",
        },
        "subjects": [
            {
                "apiGroup": "rbac.authorization.k8s.io",
                "kind": "Group",
                "name": "system:authenticated",
            }
        ],
    }
    completed = run_rbac_lint([readonly_role(), binding])
    assert completed.returncode != 0
    assert "未引用仓库内受检 ClusterRole" in completed.stderr
    assert "只允许 ServiceAccount" in completed.stderr
    assert "禁止宽泛 Group" in completed.stderr


def test_retired_dependencies_are_absent() -> None:
    for path in (ROOT / "deploy").rglob("*.yaml"):
        raw = path.read_text().lower()
        assert "k8sgpt" not in raw and "finding_ai_" not in raw, path
    collector = list(yaml.safe_load_all((ROOT / "deploy/collector/cronjob.yaml").read_text()))
    role = next(doc for doc in collector if doc["kind"] == "ClusterRole")
    assert role["rules"] == [{"apiGroups": [""], "resources": ["nodes", "namespaces"], "verbs": ["list"]}]


def test_native_diagnosis_rules():
    sample = ROOT / "deploy/examples/observability/native-diagnosis.rules"
    rules = yaml.safe_load(sample.read_text())["groups"][0]["rules"]
    assert len({rule["alert"] for rule in rules}) == len(rules)
    for rule in rules:
        assert rule["annotations"]["summary"] and rule["labels"]["severity"]
        assert re.fullmatch(r"[1-9][0-9]*m", rule["for"])
    expressions = " ".join(rule["expr"] for rule in rules)
    for signal in ("ImagePullBackOff", "CrashLoopBackOff", "kube_persistentvolumeclaim_status_phase"):
        assert signal in expressions, signal


def main() -> int:
    tests = [value for name, value in globals().items() if name.startswith("test_")]
    failures = []
    for test in tests:
        try:
            test()
            print(f"PASS: {test.__name__}")
        except Exception as exc:  # noqa: BLE001 - standalone test runner
            failures.append((test.__name__, exc))
            print(f"FAIL: {test.__name__}: {exc}", file=sys.stderr)
    if failures:
        print(json.dumps([name for name, _ in failures]), file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
