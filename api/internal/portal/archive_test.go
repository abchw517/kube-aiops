package portal

import (
	"path/filepath"
	"testing"

	"github.com/abchw517/kube-aiops/api/internal/diagnosis/finding"
	"github.com/abchw517/kube-aiops/api/internal/identitystore"
)

func TestArchiveRepeatCollisionAndAtomicity(t *testing.T) {
	db, err := identitystore.Open(filepath.Join(t.TempDir(), "archive.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	item := finding.Finding{ID: "result-a", Namespace: "orders", Resource: finding.ResourceRef{Kind: "Pod", Name: "orders", Namespace: "orders"}, Source: finding.SourceK8sGPT, Problem: "pod failed", Severity: "warning", CreatedAt: "2026-10-01T00:00:00Z", ResultUID: "uid-1"}
	save := func(items ...finding.Finding) (int64, error) {
		tx, err := db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		n, err := archiveItems(t.Context(), tx, "dev", items)
		if err != nil {
			return 0, err
		}
		return n, tx.Commit()
	}
	for _, want := range []int64{1, 0} {
		if n, err := save(item); err != nil || n != want {
			t.Fatalf("import: %d %v", n, err)
		}
	}
	next, collision := item, item
	next.ID = "result-b"
	next.ResultUID = "uid-2"
	collision.Problem = "changed"
	if _, err := save(next, collision); err == nil {
		t.Fatal("silently overwrote original")
	}
	var count int
	if err := db.QueryRow("select count(*) from diagnostic_archive").Scan(&count); err != nil || count != 1 {
		t.Fatalf("partial batch %d %v", count, err)
	}
	if _, err := save(finding.Finding{}); err == nil {
		t.Fatal("accepted invalid identity")
	}
}
