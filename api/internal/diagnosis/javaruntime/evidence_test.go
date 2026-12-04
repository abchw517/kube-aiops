package javaruntime

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"
	"time"
)

func TestJVMInfoEvidenceProjectsExpectedNumericGroups(t *testing.T) {
	output := "RUNTIME\n INPUT-ARGUMENTS    -Dpassword=sample\n                         THREAD\r\n--------------------------------------------------------------------------------\r\n                         COUNT 99\n\n" +
		"CLASS-LOADING\n LOADED-CLASS-COUNT 300\n UNLOADED-CLASS-COUNT -1\n\n" +
		"THREAD\r\n--------------------------------------------------------------------------------\r\n COUNT 13\n DEADLOCK-COUNT 0\n PEAK-COUNT 90 trailing\n STARTED-COUNT 9007199254740992\n"
	s := Session{ID: "session", Target: Target{Pod: "orders-0", PodUID: "uid", Container: "app"}}
	collected := time.Date(2026, 12, 4, 4, 0, 0, 0, time.UTC)
	e, err := newJVMInfoEvidence(s, 7, output, collected)
	if err != nil || len(e.Metrics) != 3 || e.Metrics["threads"] != 13 ||
		e.Metrics["loadedClasses"] != 300 || e.Metrics["deadlockedThreads"] != 0 ||
		e.Source != s.Target || e.SessionID != s.ID || e.PID != 7 ||
		!e.ExpiresAt.Equal(collected.Add(EvidenceRetention)) {
		t.Fatalf("unexpected evidence: %+v, error %v", e, err)
	}
	digest := e.Digest
	e.Digest = ""
	raw, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	expected := sha256.Sum256(raw)
	if digest != hex.EncodeToString(expected[:]) {
		t.Fatalf("digest does not cover the evidence payload: %q", digest)
	}
	if empty, err := newJVMInfoEvidence(s, 7, "RUNTIME\n COUNT 9\n", collected); err != nil || empty.ID != "" {
		t.Fatalf("unexpected evidence for an unsupported group: %+v, error %v", empty, err)
	}
}
