package permissions

import (
	"context"
	"database/sql"
	"path/filepath"
	"slices"
	"testing"

	"github.com/abchw517/kube-aiops/api/internal/identitystore"
	"github.com/abchw517/kube-aiops/api/internal/permissions/catalog"
	"github.com/abchw517/kube-aiops/api/internal/permissions/identity"
)

func TestJavaRuntimeScopeGrantsFollowOwnershipAndDoNotReactivate(t *testing.T) {
	ctx := t.Context()
	store, err := identitystore.Open(filepath.Join(t.TempDir(), "scope.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	admin := &Admin{store: store}
	admin.SetScopeResolvers(func(context.Context, string) (string, error) { return "development", nil },
		func(ctx context.Context, cluster, ns, line string) (bool, error) {
			var assigned bool
			err := store.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM namespace_business n
				JOIN resource_catalog_ids b ON b.stable_key=n.business
				WHERE n.cluster=? AND n.namespace=? AND b.alias=?)`, cluster, ns, line).Scan(&assigned)
			return assigned, err
		})
	if _, err := store.ExecContext(ctx, `INSERT INTO resource_catalog_ids(kind,alias,id,stable_key) VALUES
		('business-lines','platform','platform','stable-a'),('business-lines','previous','platform','stable-a'),('business-lines','payments','payments','stable-b');
		INSERT INTO namespace_business VALUES('dev','apps','stable-a'),('dev','apps','stable-b'),('other','apps','stable-a')`); err != nil {
		t.Fatal(err)
	}
	actor, err := admin.registerEmployee(ctx, "operator", identity.Principal{Subject: "ldap:operator"})
	if err != nil {
		t.Fatal(err)
	}
	platform := accessScope{Environment: "development", Cluster: "dev", Namespace: "apps", Business: "platform"}
	previous := platform
	previous.Business = "previous"
	payments := platform
	payments.Business = "payments"
	grants := []interfaceGrant{{catalog.JavaRuntimeRead, previous}, {catalog.JavaSessionCreate, platform}, {catalog.JavaSessionCommand, payments}}
	if err := admin.validateInterfaceGrants(ctx, grants); err != nil {
		t.Fatal(err)
	}
	if err := admin.validateInterfaceGrants(ctx, []interfaceGrant{{catalog.JavaRuntimeRead, accessScope{Environment: "development", Cluster: "dev", Namespace: "apps"}}}); err == nil {
		t.Fatal("JVM grant without assigned business was accepted")
	}
	if err := admin.editPlatform(ctx, func(state *platformState, _ *sql.Tx) error {
		state.Roles["operator"] = platformRole{ID: "operator", Name: "JVM operator", Grants: grants}
		account := state.Accounts[actor.Subject]
		account.Roles = []string{"operator"}
		state.Accounts[actor.Subject] = account
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	check := func(cluster, ns, code string, want ...string) {
		t.Helper()
		lines, err := admin.JavaRuntimeBusinesses(ctx, actor, cluster, ns, code)
		if err != nil || !slices.Equal(lines, want) {
			t.Fatalf("%s %s/%s grants=%v want=%v err=%v", code, cluster, ns, lines, want, err)
		}
	}
	check("dev", "apps", catalog.JavaSessionCreate, "stable-a")
	check("dev", "apps", catalog.JavaSessionCommand)
	check("other", "apps", catalog.JavaRuntimeRead)
	check("dev", "kube-system", catalog.JavaRuntimeRead)

	tx, err := store.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "DELETE FROM namespace_business WHERE cluster='dev' AND namespace='apps' AND business='stable-a'"); err != nil {
		t.Fatal(err)
	}
	if err := PruneJavaRuntimeGrants(ctx, tx, "dev"); err != nil {
		t.Fatal(err)
	}
	if err := verifyJavaGrantBindings(ctx, tx, grants); err != errJavaGrantBindingChanged {
		t.Fatalf("stale role save: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	check("dev", "apps", catalog.JavaSessionCreate)
	if _, err := store.ExecContext(ctx, "INSERT INTO namespace_business VALUES('dev','apps','stable-a')"); err != nil {
		t.Fatal(err)
	}
	check("dev", "apps", catalog.JavaSessionCreate)
	state, err := admin.platform(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if saved := state.Roles["operator"].Grants; !slices.Equal(saved, []interfaceGrant{{catalog.JavaSessionCommand, payments}}) {
		t.Fatalf("revoke affected other business grants: %v", saved)
	}
}
