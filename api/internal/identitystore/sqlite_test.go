package identitystore

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"github.com/abchw517/kube-aiops/api/internal/permissions/identity"
)

func TestIdentityPersistenceAndAtomicImport(t *testing.T) {
	path := filepath.Join(t.TempDir(), "identity.db")
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	account := identity.LocalAccount{Username: "alice", Hash: "fixture-hash", Groups: []string{"ops"}}
	if err := store.Import(ctx, []identity.LocalAccount{account}, []byte("policy-1")); err != nil {
		t.Fatal(err)
	}
	if err := store.Import(ctx, []identity.LocalAccount{account, account}, []byte("invalid")); err == nil {
		t.Fatal("expected duplicate import to fail")
	}
	if err := store.Import(ctx, nil, []byte("policy-2")); err != nil {
		t.Fatal(err)
	}
	principal := identity.Principal{Subject: "ldap:cn=bob,dc=example", Groups: []string{"ldap:cn=ops,dc=example"}}
	if err := store.RecordLDAPLogin(ctx, "bob", principal); err != nil {
		t.Fatal(err)
	}
	if err := store.RecordLDAPLogin(ctx, "bob@example", principal); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	got, err := store.LocalAccount(ctx, "alice")
	if err != nil || got.Hash != account.Hash || len(got.Groups) != 1 || got.Groups[0] != "ops" {
		t.Fatalf("account was not retained: %v", err)
	}
	policy, err := store.Policy(ctx)
	if err != nil || string(policy) != "policy-2" {
		t.Fatalf("policy was not retained: %v", err)
	}
	var username string
	if err := store.QueryRow("SELECT username FROM ldap_accounts WHERE subject=?", principal.Subject).Scan(&username); err != nil || username != "bob@example" {
		t.Fatalf("LDAP login was not updated: %v", err)
	}
	if err := store.Import(ctx, []identity.LocalAccount{}, policy); err != nil {
		t.Fatal(err)
	}
	if _, err := store.LocalAccount(ctx, "alice"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("account was not removed: %v", err)
	}
}

// TestAuditRetentionMigrationPreservesConfiguredDays 验证既有保留策略升级后可设置 0。
func TestAuditRetentionMigrationPreservesConfiguredDays(t *testing.T) {
	path := filepath.Join(t.TempDir(), "identity.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE operation_audit_retention (
		risk TEXT PRIMARY KEY CHECK (risk IN ('低','中','高')),
		days INTEGER NOT NULL CHECK (days BETWEEN 1 AND 106751991167300)
	); INSERT INTO operation_audit_retention VALUES ('低',2),('中',4),('高',6);`)
	if err != nil {
		db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	var low, medium, high int64
	if err := store.QueryRow(`SELECT
		(SELECT days FROM operation_audit_retention WHERE risk='低'),
		(SELECT days FROM operation_audit_retention WHERE risk='中'),
		(SELECT days FROM operation_audit_retention WHERE risk='高')`).Scan(&low, &medium, &high); err != nil || low != 2 || medium != 4 || high != 6 {
		t.Fatalf("configured values were not preserved: %d %d %d, %v", low, medium, high, err)
	}
	if _, err := store.Exec("UPDATE operation_audit_retention SET days=0 WHERE risk='低'"); err != nil {
		t.Fatal(err)
	}
}

func TestAuditReferenceMigrationPreservesLegacyEvents(t *testing.T) {
	path := filepath.Join(t.TempDir(), "identity.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE operation_audit (
  id INTEGER PRIMARY KEY, created_at INTEGER NOT NULL, actor TEXT NOT NULL, action TEXT NOT NULL,
  risk TEXT NOT NULL, target TEXT NOT NULL, result TEXT NOT NULL, reason TEXT NOT NULL, batch TEXT NOT NULL
 );
 INSERT INTO operation_audit VALUES (42,100,'local:admin','登录','低','admin','成功','','');`)
	closeErr := db.Close()
	if err != nil || closeErr != nil {
		t.Fatalf("prepare legacy database: %v %v", err, closeErr)
	}
	for range 2 {
		store, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		var actor, reference string
		err = store.QueryRow("SELECT actor, reference FROM operation_audit WHERE id=42").Scan(&actor, &reference)
		closeErr = store.Close()
		if err != nil || closeErr != nil || actor != "local:admin" || reference != "" {
			t.Fatalf("legacy audit changed after opening: %q %q %v %v", actor, reference, err, closeErr)
		}
	}
}

func TestRetirementUpgradePreservesEnvironmentLockAndDisablesLegacyTrigger(t *testing.T) {
	path := filepath.Join(t.TempDir(), "upgrade.db")
	original, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = original.Exec(`
 INSERT INTO managed_clusters(id, document, token_hash, reported_at, snapshot)
 VALUES('locked','{"mode":"push"}','old-hash',120,'[{"source":"k8sgpt"}]'),
 ('pending','{"mode":"push"}','other-hash',130,'[{"source":"k8sgpt"}]');
 INSERT INTO cluster_collection(id,first_at) VALUES('locked',100);
 CREATE TRIGGER cluster_snapshot_collected AFTER UPDATE OF snapshot ON managed_clusters
 BEGIN INSERT OR IGNORE INTO cluster_collection(id,first_at) VALUES(NEW.id,NEW.reported_at); END;`)
	if err != nil {
		t.Fatal(err)
	}
	if err = original.Close(); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		db, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = db.Exec("UPDATE managed_clusters SET snapshot=snapshot WHERE id='pending'"); err != nil {
			t.Fatal(err)
		}
		var first, count int
		if err = db.QueryRow("SELECT first_at FROM cluster_collection WHERE id='locked'").Scan(&first); err != nil || first != 100 {
			t.Fatalf("lost first collection %v %v", first, err)
		}
		if err = db.QueryRow("SELECT count(*) FROM cluster_collection WHERE id='pending'").Scan(&count); err != nil || count != 0 {
			t.Fatalf("legacy snapshot unexpectedly locked environment %v %v", count, err)
		}
		if err = db.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
