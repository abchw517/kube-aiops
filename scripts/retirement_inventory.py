#!/usr/bin/env python3
"""Report affected stored grants and bindings from an offline SQLite backup."""
import argparse
import json
import sqlite3
from contextlib import closing
from pathlib import Path

DISABLED = {
    "diagnosis.finding.list", "diagnosis.finding.summary", "diagnosis.review.run",
    "diagnosis.review.chat", "diagnosis.review.save",
}
ARCHIVE = {"diagnosis.finding.read", "diagnosis.review.read"}


def report(db, file_bindings):
    state = json.loads(db.execute("SELECT document FROM platform_identity WHERE id=1").fetchone()[0])
    roles = {}
    for name, role in (state.get("roles") or {}).items():
        changes = []
        for grant in role.get("grants") or []:
            code = grant["code"]
            if code not in DISABLED | ARCHIVE:
                continue
            scope = grant.get("scope") or {}
            changes.append({
                "code": code, "effect": "disabled" if code in DISABLED else "archive-only",
                "scope": {k: scope[k] for k in ("environment", "business", "cluster", "namespace") if k in scope},
            })
        if changes:
            roles[name] = changes
    groups = {}
    for name, group in (state.get("groups") or {}).items():
        affected = sorted(roles.keys() & set(group.get("roles") or []))
        if affected:
            groups[name] = affected
    accounts = {}
    for name, account in (state.get("accounts") or {}).items():
        direct = roles.keys() & set(account.get("roles") or [])
        inherited = groups.keys() & set(account.get("groups") or [])
        if direct or inherited:
            affected = direct.union(*(groups[group] for group in inherited))
            accounts[name] = {"direct": sorted(direct), "groups": sorted(inherited),
                              "affectedRoles": sorted(affected),
                              "disabled": bool(account.get("disabled") or account.get("directoryDisabled"))}

    bindings = []

    def inspect(origin, scope):
        if scope.get("source") == "finding":
            keys = ("sourceId", "clusterId", "namespace", "environmentId", "businessId")
            bindings.append({"origin": origin, "scope": {k: scope.get(k, "") for k in keys}})

    if db.execute("SELECT 1 FROM sqlite_master WHERE type='table' AND name='holmes_workspace'").fetchone():
        for row in db.execute("SELECT document FROM holmes_workspace WHERE kind='binding' ORDER BY id"):
            inspect("workspace", json.loads(row[0])["scope"])
    for entry in file_bindings:
        inspect("file", entry)
    return {"roles": roles, "groups": groups, "accounts": accounts, "inactiveBindings": bindings}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("backup", type=Path)
    parser.add_argument("--bindings", type=Path)
    args = parser.parse_args()
    file_bindings = json.loads(args.bindings.read_text(encoding="utf-8")) if args.bindings else []
    with closing(sqlite3.connect(args.backup.resolve().as_uri() + "?mode=ro", uri=True)) as db:
        print(json.dumps(report(db, file_bindings), ensure_ascii=False, indent=2, sort_keys=True))


if __name__ == "__main__":
    main()
