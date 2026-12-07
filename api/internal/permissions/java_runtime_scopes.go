package permissions

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"

	"github.com/abchw517/kube-aiops/api/internal/permissions/authorization"
	"github.com/abchw517/kube-aiops/api/internal/permissions/catalog"
	"github.com/abchw517/kube-aiops/api/internal/permissions/identity"
)

const javaNamespaceScope = "JVM 命名空间"

func javaNamespacePermission(code string) bool {
	point, exists := catalog.Find(code)
	return exists && point.Scope == javaNamespaceScope
}

// JavaRuntimeBusinesses returns stable IDs for currently assigned business lines
// on which the same identity has both JVM read and the requested permission.
func (a *Admin) JavaRuntimeBusinesses(ctx context.Context, p identity.Principal, cluster, namespace, operation string) ([]string, error) {
	if MustChangePassword(p) || !javaNamespacePermission(operation) {
		return nil, nil
	}
	rows, err := a.store.QueryContext(ctx, `SELECT DISTINCT n.business,b.alias FROM namespace_business n
		JOIN resource_catalog_ids b ON b.kind='business-lines' AND b.stable_key=n.business
		WHERE n.cluster=? AND n.namespace=? ORDER BY n.business`, cluster, namespace)
	if err != nil {
		return nil, err
	}
	var assignments [][2]string
	for rows.Next() {
		var binding [2]string
		if err := rows.Scan(&binding[0], &binding[1]); err != nil {
			rows.Close()
			return nil, err
		}
		assignments = append(assignments, binding)
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(assignments) == 0 {
		return nil, err
	}
	if IsAdministrator(p) {
		out := make([]string, 0, len(assignments))
		for _, binding := range assignments {
			if !slices.Contains(out, binding[0]) {
				out = append(out, binding[0])
			}
		}
		return out, nil
	}
	if !UsesInterfaceRoles(p) || a.clusterEnvironment == nil {
		return nil, nil
	}
	scope := authorization.NamespaceScope(cluster, namespace)
	a.mu.RLock()
	denied := a.policy != nil && a.policy.Denies(authorization.DecisionRequest{
		Principal: p, Capability: authorization.CapabilityResourcesRead, Scope: scope,
	})
	a.mu.RUnlock()
	if denied {
		return nil, nil
	}
	environment, err := a.clusterEnvironment(ctx, cluster)
	if err != nil || environment == "" {
		return nil, err
	}
	state, err := a.platform(ctx)
	if err != nil {
		return nil, err
	}
	account := state.Accounts[p.Subject]
	if account.ID == "" || account.Disabled || account.DirectoryDisabled || account.MustChange || account.Generation != p.SessionVersion {
		return nil, nil
	}
	aliases := make(map[string]string)
	for _, binding := range assignments {
		aliases[binding[1]] = binding[0]
	}
	allowed := make(map[string]map[string]bool)
	for id := range state.roleSources(account) {
		for _, grant := range state.role(id).Grants {
			scope := grant.Scope
			business := aliases[scope.Business]
			if business == "" || scope.Cluster != cluster || scope.Namespace != namespace || scope.Environment != environment {
				continue
			}
			if allowed[business] == nil {
				allowed[business] = make(map[string]bool)
			}
			allowed[business][grant.Code] = true
		}
	}
	var out []string
	for business, codes := range allowed {
		if codes[catalog.JavaRuntimeRead] && codes[operation] {
			out = append(out, business)
		}
	}
	slices.Sort(out)
	return out, nil
}

var errJavaGrantBindingChanged = errors.New("命名空间归属已变化，请重新选择授权范围")

func verifyJavaGrantBindings(ctx context.Context, tx *sql.Tx, grants []interfaceGrant) error {
	for _, grant := range grants {
		if !javaNamespacePermission(grant.Code) {
			continue
		}
		scope := grant.Scope
		var valid bool
		err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM namespace_business n
			JOIN resource_catalog_ids b ON b.kind='business-lines' AND b.stable_key=n.business
			WHERE n.cluster=? AND n.namespace=? AND b.alias=?)`, scope.Cluster, scope.Namespace, scope.Business).Scan(&valid)
		if err != nil {
			return err
		}
		if !valid {
			return errJavaGrantBindingChanged
		}
	}
	return nil
}

// PruneJavaRuntimeGrants runs in the ownership write transaction, using the
// final set of associations so that an unchanged binding keeps its grants.
func PruneJavaRuntimeGrants(ctx context.Context, tx *sql.Tx, cluster string) error {
	rows, err := tx.QueryContext(ctx, `SELECT n.namespace,b.alias FROM namespace_business n
		JOIN resource_catalog_ids b ON b.kind='business-lines' AND b.stable_key=n.business WHERE n.cluster=?`, cluster)
	if err != nil {
		return err
	}
	bindings := make(map[[2]string]bool)
	for rows.Next() {
		var binding [2]string
		if err := rows.Scan(&binding[0], &binding[1]); err != nil {
			rows.Close()
			return err
		}
		bindings[binding] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	state, err := readPlatform(tx.QueryRowContext(ctx, "SELECT document FROM platform_identity WHERE id=1"))
	if err != nil {
		return err
	}
	changed := false
	for id, role := range state.Roles {
		size := len(role.Grants)
		role.Grants = slices.DeleteFunc(role.Grants, func(grant interfaceGrant) bool {
			return javaNamespacePermission(grant.Code) && grant.Scope.Cluster == cluster &&
				!bindings[[2]string{grant.Scope.Namespace, grant.Scope.Business}]
		})
		if len(role.Grants) != size {
			changed = true
			state.Roles[id] = role
		}
	}
	if !changed {
		return nil
	}
	raw, err := json.Marshal(state)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "UPDATE platform_identity SET document=? WHERE id=1", string(raw))
	return err
}
