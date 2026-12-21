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
	saved, err := db.SaveJavaConsolePolicy(ctx, "dev", "base", initial)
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
	if _, err = db.SaveJavaConsolePolicy(ctx, "dev", "base", p); err != nil {
		t.Fatal(err)
	}
	if _, err = db.SaveJavaConsolePolicy(ctx, "dev", "base", saved); !errors.Is(err, ErrJavaPolicyChanged) {
		t.Fatalf("stale save: %v", err)
	}
	if _, err = db.ExecContext(ctx, "UPDATE java_console_policies SET blacklist='corrupt'"); err != nil {
		t.Fatal(err)
	}
	if _, err = db.JavaConsolePolicy(ctx, "dev", "base"); err == nil {
		t.Fatal("corrupt data must not produce default-allow policy")
	}
}
