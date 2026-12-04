package incident

import (
	"context"
	"encoding/json"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/diagnosis/javaruntime"
	"github.com/abchw517/kube-aiops/api/internal/permissions/identity"
)

func alertJavaTarget(scope ObservabilityScope, labels map[string]string) *javaruntime.Target {
	if labels["java_runtime_diagnostics"] != "true" {
		return nil
	}
	target := javaruntime.Target{
		Cluster: scope.Cluster, Namespace: labels["namespace"], Pod: labels["pod"], PodUID: labels["pod_uid"],
		Container: labels["container"], ContainerID: labels["container_id"],
	}
	if javaruntime.ValidateTarget(target) != nil {
		return nil
	}
	return &target
}

// JavaAlertTarget resolves a current Alertmanager record using the existing
// connector and namespace grants. It never invokes an execution adapter.
func (s *Server) JavaAlertTarget(ctx context.Context, actor identity.Principal, sourceID, id string) (javaruntime.Target, error) {
	var empty javaruntime.Target
	if !validID(sourceID) || !validID(id) || s.Observability == nil || s.Zabbix == nil {
		return empty, ErrNotFound
	}
	d, err := s.Store.obsByID(ctx, sourceID)
	if err != nil {
		return empty, err
	}
	if !d.Enabled || d.Kind != "alertmanager" || !s.obsAllowed(d.ObservabilitySource) {
		return empty, ErrNotFound
	}
	if err := s.obsScope(ctx, actor, ConnectorRead, d.Scope); err != nil {
		return empty, err
	}
	if d.Failed || d.SyncedAt == 0 || time.Since(time.Unix(d.SyncedAt, 0)) > 2*time.Minute {
		return empty, ErrConflict
	}
	var alerts []ObservabilityAlert
	if err := json.Unmarshal(d.snapshot, &alerts); err != nil {
		return empty, err
	}
	for _, alert := range alerts {
		if alert.ID != id || alert.State != "active" || alert.JavaTarget == nil {
			continue
		}
		t := *alert.JavaTarget
		if t.Cluster != d.Scope.Cluster || t.Namespace != alert.Namespace || javaruntime.ValidateTarget(t) != nil {
			return empty, ErrNotFound
		}
		allowed, err := s.Observability.AlertNamespace(ctx, d.Scope, t.Namespace)
		if err != nil {
			return empty, err
		}
		if !allowed {
			return empty, ErrNotFound
		}
		scope := Scope{EnvironmentID: d.Scope.Environment, BusinessID: d.Scope.Business, ClusterID: t.Cluster, Namespace: t.Namespace}
		if err := s.require(ctx, actor, ConnectorRead, scope, false); err != nil {
			return empty, err
		}
		return t, nil
	}
	return empty, ErrNotFound
}
