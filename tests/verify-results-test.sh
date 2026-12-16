#!/usr/bin/env bash
set -euo pipefail

# Verify historical archive imports and existing environment locks.
cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.."
go test -count=1 ./api/internal/portal -run 'Test(ArchiveRepeatCollisionAndAtomicity|ManagedIdentityBootstrap)$'
go test -count=1 ./api/internal/identitystore -run '^TestRetirementUpgradePreservesEnvironmentLockAndDisablesLegacyTrigger$'
