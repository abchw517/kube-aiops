#!/usr/bin/env bash
set -euo pipefail

# Validate the independent alert and evidence sources.
cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.."
go test -count=1 ./api/internal/diagnosis/incident -run 'Test(Alertmanager|Observability|HealthInvestigation|WebhookDraftTestDeliveryAndAlertLifecycle)'
