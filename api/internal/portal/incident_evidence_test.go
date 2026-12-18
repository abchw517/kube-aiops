package portal

import (
	"encoding/json"
	"github.com/abchw517/kube-aiops/api/internal/diagnosis/incident"
	jr "github.com/abchw517/kube-aiops/api/internal/diagnosis/javaruntime"
	"testing"
	"time"
)

func TestRuntimeProjection(t *testing.T) {
	now := time.Now()
	s := jr.Session{ID: "one", Target: jr.Target{PodUID: "uid", ContainerID: "id"}, ExpiresAt: now.Add(time.Minute)}
	e := jr.Evidence{SessionID: s.ID, Template: jr.JVMInfoTemplate, Source: s.Target, Metrics: map[string]int64{"threads": 12, "other": 42}, ExpiresAt: s.ExpiresAt, CollectedAt: now}
	if got := runtimeProjection(s, e, now, now); len(got) != 1 || *got[0].Value != 12 {
		t.Fatal(got)
	}
	if runtimeProjection(s, e, now, now.Add(time.Hour)) != nil {
		t.Fatal("expired")
	}
	e.Source.ContainerID = "new"
	if runtimeProjection(s, e, now, now) != nil {
		t.Fatal("container drift")
	}
}
func TestCallEvidenceTool(t *testing.T) {
	calls := 0
	exchange := func(req map[string]any, n int) (mcpReply, error) {
		calls++
		var r mcpReply
		if req["method"] != "tools/call" || req["params"].(map[string]any)["name"] != "slow" {
			t.Error(req)
		}
		return r, nil
	}
	if _, err := callEvidenceTool(nil, exchange, "slow", incident.Incident{}); err == nil || calls != 0 {
		t.Fatal("unapproved invocation")
	}
	data, err := callEvidenceTool([]string{"slow"}, func(req map[string]any, n int) (mcpReply, error) {
		r, _ := exchange(req, n)
		r.Result.Structured = json.RawMessage(`{"value":9}`)
		return r, nil
	}, "slow", incident.Incident{})
	if err != nil || string(data) != `{"value":9}` || calls != 1 {
		t.Fatal(err)
	}
}
