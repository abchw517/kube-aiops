package main

import (
	"github.com/abchw517/kube-aiops/api/internal/diagnosis/incident"
	"github.com/abchw517/kube-aiops/api/internal/identitystore"
	"os"
	"path/filepath"
	"testing"
)

func TestSnapshot(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "portal #1.db")
	db, err := identitystore.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = incident.Open(t.Context(), db.DB, nil); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("PRAGMA journal_mode=WAL"); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO diagnostic_delivery(id,incident_id,kind,created,route,state) VALUES('n','i','created',1,'','pending')`); err != nil {
		t.Fatal(err)
	}
	dest, restored := filepath.Join(dir, "snapshot.db"), filepath.Join(dir, "restored.db")
	r, err := execute(t.Context(), []string{"backup", src, dest})
	if err != nil || r.Counts["deliveriesPending"] != 1 || len(r.SHA) != 64 {
		t.Fatal(r, err)
	}
	if info, e := os.Stat(dest); e != nil || info.Mode().Perm() != 0600 {
		t.Fatal("permissions")
	}
	if _, err = execute(t.Context(), []string{"verify", dest, r.SHA}); err != nil {
		t.Fatal(err)
	}
	if _, err = execute(t.Context(), []string{"restore", dest, "bad", restored}); err == nil {
		t.Fatal("unverified restore")
	}
	if _, err = execute(t.Context(), []string{"restore", dest, r.SHA, restored}); err != nil {
		t.Fatal(err)
	}
	if _, err = execute(t.Context(), []string{"restore", dest, r.SHA, restored}); err == nil {
		t.Fatal("overwrite")
	}
	if r, err = execute(t.Context(), []string{"status", restored}); err != nil || r.Counts["deliveriesPending"] != 1 {
		t.Fatal("replay", err)
	}
}
