package identitystore

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/abchw517/kube-aiops/api/internal/diagnosis/javaruntime"
)

func TestJavaConsolePolicyScopesAndRevision(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "console.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	initial := javaruntime.ConsolePolicy{Blacklist: []string{"all"}, Whitelist: []string{"jvm"}}
	saved, err := db.SaveJavaConsolePolicy(ctx, "dev", "base", ConsoleVersion{ConsolePolicy: initial, Actor: "alice", Reason: "test"})
	if err != nil || saved.Revision != 1 {
		t.Fatal(saved, err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, scope := range [][2]string{{"prod", "base"}, {"dev", "other"}} {
		p, err := db.JavaConsolePolicy(ctx, scope[0], scope[1])
		if err != nil || p.Revision != 0 || p.Decision("trace") != "default" {
			t.Fatal(p, err)
		}
	}
	p, err := db.JavaConsolePolicy(ctx, "dev", "base")
	if err != nil || p.Decision("jvm") != "whitelist" || p.Decision("memory") != "denied" {
		t.Fatal(p, err)
	}
	p.Whitelist = []string{}
	if _, err = db.SaveJavaConsolePolicy(ctx, "dev", "base", ConsoleVersion{ConsolePolicy: p, Actor: "alice", Reason: "test"}); err != nil {
		t.Fatal(err)
	}
	if _, err = db.SaveJavaConsolePolicy(ctx, "dev", "base", ConsoleVersion{ConsolePolicy: saved, Actor: "alice", Reason: "test"}); !errors.Is(err, ErrJavaPolicyChanged) {
		t.Fatalf("stale save: %v", err)
	}
	if _, err = db.ExecContext(ctx, "UPDATE java_console_policies SET blacklist='corrupt'"); err != nil {
		t.Fatal(err)
	}
	if _, err = db.JavaConsolePolicy(ctx, "dev", "base"); err == nil {
		t.Fatal("corrupt data must not produce default-allow policy")
	}
}

func TestConsoleHistoryUpgradeIsolationAndAtomicRollback(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "legacy.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, `INSERT INTO java_console_policies VALUES('dev','orders','["ALL"]','["jvm"]',8)`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	db, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	history, err := db.ConsoleVersions(ctx, "dev", "orders", "", 0)
	if err != nil || len(history) != 1 || history[0].Actor != "" || history[0].Revision != 8 || history[0].ChangedAt != "" {
		t.Fatal(history, err)
	}
	change := ConsoleVersion{Actor: "operator", Reason: "限制跟踪", ConsolePolicy: javaruntime.ConsolePolicy{Revision: 8, Blacklist: []string{"trace"}, Whitelist: []string{}}}
	if _, err = db.SaveJavaConsolePolicy(ctx, "dev", "orders", change); err != nil {
		t.Fatal(err)
	}
	source := int64(8)
	rollback := ConsoleVersion{Actor: "reviewer", Reason: "恢复已核验版本", SourceRevision: &source, ConsolePolicy: javaruntime.ConsolePolicy{Revision: 9}}
	v, err := db.SaveJavaConsolePolicy(ctx, "dev", "orders", rollback)
	if err != nil || v.Revision != 10 || v.Decision("jvm") != "whitelist" || v.Decision("trace") != "denied" {
		t.Fatal(v, err)
	}
	if _, err = db.SaveJavaConsolePolicy(ctx, "dev", "orders", rollback); !errors.Is(err, ErrJavaPolicyChanged) {
		t.Fatal(err)
	}
	for _, q := range []string{"reviewer", "恢复", "v10"} {
		vs, err := db.ConsoleVersions(ctx, "dev", "orders", q, 0)
		if err != nil || len(vs) != 1 || vs[0].ChangedAt == "" || vs[0].SourceRevision == nil || *vs[0].SourceRevision != 8 {
			t.Fatal(vs, err)
		}
	}
	vs, err := db.ConsoleVersions(ctx, "dev", "orders", "TRACE", 10)
	if err != nil || len(vs) != 1 || vs[0].Revision != 9 {
		t.Fatal(vs, err)
	}
	if vs, err = db.ConsoleVersions(ctx, "dev", "other", "", 0); err != nil || len(vs) != 0 {
		t.Fatal(vs, err)
	}
	if _, err = db.ExecContext(ctx, `CREATE TRIGGER reject_version BEFORE INSERT ON java_console_policy_versions BEGIN SELECT RAISE(ABORT,'test'); END`); err != nil {
		t.Fatal(err)
	}
	change.Revision = 10
	if _, err = db.SaveJavaConsolePolicy(ctx, "dev", "orders", change); err == nil {
		t.Fatal("unexpected commit")
	}
	if v, err = db.JavaConsolePolicy(ctx, "dev", "orders"); err != nil || v.Revision != 10 || v.Decision("jvm") != "whitelist" {
		t.Fatal(v, err)
	}
}
