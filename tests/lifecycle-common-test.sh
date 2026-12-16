#!/usr/bin/env bash
set -euo pipefail

# Exercise native collection through the existing CI entry point.
cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.."
go test -count=1 ./api/internal/portal -run 'Test(PullCollectionLocksEnvironmentAndKeepsLastValidNodeSample|LocalNodeRecheckAfterRBACRepair|ClusterSnapshotIsolationAndReplacement)$'
