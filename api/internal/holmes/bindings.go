package holmes

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
)

const pilotEndpoint = "http://holmes-pilot-holmes.holmes-pilot.svc"

var (
	ErrWikiModeInvalid   = errors.New("知识问答路由无效，请核对 HOLMES_WIKI_MODE")
	ErrModelNotFound     = errors.New("Holmes 未返回所选模型别名")
	ErrAlreadyBound      = errors.New("该数据范围已绑定，请在列表中编辑")
	ErrDeploymentBinding = errors.New("同一范围存在部署绑定，请先在部署侧处理")
)

// Only deployment configuration can select a network destination or supply credentials.
func portalService(source string) binding {
	if source == JavaRuntimeSource {
		return javaService()
	}
	if source == "wiki" {
		if WikiMode() == "pilot" {
			return pilotService()
		}
		if WikiMode() != "dedicated" {
			return binding{}
		}
		endpoint := strings.TrimRight(strings.TrimSpace(os.Getenv("HOLMES_WIKI_ENDPOINT")), "/")
		if endpoint == strings.TrimRight(pilotService().Endpoint, "/") {
			return binding{}
		}
		return binding{Endpoint: endpoint, APIKey: os.Getenv("HOLMES_WIKI_API_KEY")}
	}
	return pilotService()
}

func pilotService() binding {
	endpoint := strings.TrimSpace(os.Getenv("HOLMES_PILOT_ENDPOINT"))
	if endpoint == "" {
		endpoint = pilotEndpoint
	}
	return binding{Endpoint: endpoint, APIKey: os.Getenv("HOLMES_PILOT_API_KEY")}
}

type scopeBinding struct {
	Scope Scope  `json:"scope"`
	Model string `json:"model"`
}

func (b scopeBinding) resolve(version int) binding {
	service := portalService(b.Scope.Source)
	service.Scope, service.Model, service.BindingVersion = b.Scope, b.Model, version
	return service
}

type PortalService struct {
	Address string `json:"address,omitempty"`
	Status  string `json:"status"`
}

func PilotStatus(ctx context.Context) PortalService {
	service := pilotService()
	u, err := endpointFor(service, "")
	if err != nil {
		return PortalService{Status: "invalid"}
	}
	status := "unreachable"
	if checkService(ctx, service) == nil {
		status = "ready"
	}
	return PortalService{Address: u.String(), Status: status}
}

func DiscoverPortalModels(ctx context.Context, source string) ([]string, error) {
	if source == "wiki" && WikiMode() != "dedicated" && WikiMode() != "pilot" {
		return nil, ErrWikiModeInvalid
	}
	service := portalService(source)
	if service.Endpoint == "" {
		return nil, ErrUnconfigured
	}
	return discoverBindingModels(ctx, service, source)
}

// Model discovery reads metadata only. Persisting a Java binding also requires
// an isolated service because the binding enables evidence investigation.
func validatePortalBindingModel(ctx context.Context, source, model string) error {
	aliases, err := DiscoverPortalModels(ctx, source)
	if err != nil {
		return err
	}
	if !slices.Contains(aliases, model) {
		return ErrModelNotFound
	}
	if source == JavaRuntimeSource {
		client := javaHTTPClient()
		return checkJavaService(ctx, &client, javaService())
	}
	return nil
}

func BindPortalScope(ctx context.Context, scope Scope, model string) error {
	w := WorkspaceFrom(ctx)
	if w == nil {
		return ErrUnavailable
	}
	// A legacy scope keeps its existing routing and credentials.
	bindings, err := readBindings()
	if err == nil && slices.ContainsFunc(bindings, func(b binding) bool { return b.Scope == scope }) {
		return ErrAlreadyBound
	}
	if err := validatePortalBindingModel(ctx, scope.Source, model); err != nil {
		return err
	}
	doc, err := json.Marshal(scopeBinding{Scope: scope, Model: model})
	if err != nil {
		return err
	}
	id := ScopeID(scope)
	result, err := w.db.ExecContext(ctx, `INSERT INTO holmes_workspace (kind,id,version,document)
		VALUES ('binding', ?, COALESCE(
			(SELECT version+1 FROM holmes_workspace WHERE kind='binding-retired' AND id=?),1), ?)
		ON CONFLICT DO NOTHING`, id, id, doc)
	err = requireWorkspaceWrite(result, err)
	if errors.Is(err, ErrConflict) {
		return ErrAlreadyBound
	}
	return err
}

func managedBinding(ctx context.Context, w *Workspace, scope Scope, version int) (Entry[scopeBinding], error) {
	entry, err := GetEntry[scopeBinding](ctx, w, "binding", ScopeID(scope))
	if err == nil && (version <= 0 || version != entry.Version || entry.Data.Scope != scope) {
		err = ErrConflict
	}
	return entry, err
}

func UpdatePortalScope(ctx context.Context, scope Scope, version int, model string) error {
	w := WorkspaceFrom(ctx)
	if w == nil {
		return ErrUnavailable
	}
	entry, err := managedBinding(ctx, w, scope, version)
	if err != nil {
		return err
	}
	if err := validatePortalBindingModel(ctx, scope.Source, model); err != nil {
		return err
	}
	entry.Data.Model = model
	return SaveEntry(ctx, w, "binding", entry)
}

func DeletePortalScope(ctx context.Context, scope Scope, version, connectionVersion int) error {
	w := WorkspaceFrom(ctx)
	if w == nil {
		return ErrUnavailable
	}
	entry, err := managedBinding(ctx, w, scope, version)
	if err != nil {
		return err
	}
	bindings, err := readBindings()
	if err != nil && !errors.Is(err, ErrUnconfigured) {
		return err
	}
	if slices.ContainsFunc(bindings, func(b binding) bool { return b.Scope == scope }) {
		return ErrDeploymentBinding
	}
	tx, err := w.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	result, err := tx.ExecContext(ctx, `DELETE FROM holmes_workspace
		WHERE kind='binding' AND id=? AND version=? AND ?=COALESCE(
			(SELECT version FROM holmes_workspace WHERE kind='connection' AND id=?),0)`,
		entry.ID, entry.Version, connectionVersion, entry.ID)
	if err := requireWorkspaceWrite(result, err); err != nil {
		return err
	}
	// Retain only the revision so a later binding of this scope rejects stale requests.
	if _, err := tx.ExecContext(ctx, `INSERT INTO holmes_workspace (kind,id,version,document)
		VALUES ('binding-retired', ?, ?, '{}')
		ON CONFLICT(kind,id) DO UPDATE SET version=max(holmes_workspace.version,excluded.version)`, entry.ID, entry.Version); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM holmes_workspace WHERE kind='connection' AND id=?`, entry.ID); err != nil {
		return err
	}
	return tx.Commit()
}
