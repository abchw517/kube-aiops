package wiki

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/abchw517/kube-aiops/api/internal/adminhttp"
	"github.com/abchw517/kube-aiops/api/internal/diagnosis/finding"
	"github.com/abchw517/kube-aiops/api/internal/permissions"
	"github.com/abchw517/kube-aiops/api/internal/permissions/authorization"
	"github.com/abchw517/kube-aiops/api/internal/permissions/identity"
)

// IncidentLookup returns an authorized, sanitized event and saved revision.
type IncidentLookup func(context.Context, identity.Principal, string, string) (finding.Finding, int, string, error)

func currentRevision(ctx context.Context, tx *sql.Tx, key string, version int) bool {
	fields := strings.Split(key, ":")
	if len(fields) != 3 || fields[0] != "incident" {
		return false
	}
	var current int
	return tx.QueryRowContext(ctx, "SELECT MAX(version) FROM diagnostic_rca_revision WHERE run_id=?", fields[2]).Scan(&current) == nil && current == version
}

type findingLink struct {
	KnowledgeID  string `json:"knowledgeId"`
	Title        string `json:"title,omitempty"`
	WikiRevision int    `json:"wikiRevision"`
	FindingSource
}

func (a *Service) incidentKnowledge(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	ctx := r.Context()
	id, run := r.URL.Query().Get("id"), r.URL.Query().Get("runId")
	preview := run == "" && r.Method == http.MethodGet && r.URL.Query().Get("preview") == "1"
	if a.lookupIncident == nil || id == "" || (run == "" && !preview) || len(id)+len(run) > 240 || strings.Contains(id+run, ":") {
		http.NotFound(w, r)
		return
	}
	safe, version, conclusion, err := a.lookupIncident(ctx, p, id, run)
	if err != nil || safe.ID != id || safe.Cluster == "" || (!preview && version < 1) {
		http.NotFound(w, r)
		return
	}
	key := "incident:" + id + ":" + run
	source := FindingSource{Cluster: safe.Cluster, Namespace: safe.Namespace, ID: key, Revision: version}
	if r.Method == http.MethodGet {
		scope := authorization.NamespaceScope(source.Cluster, source.Namespace)
		if allowed, err := a.permit(ctx, p, "diagnosis.related.read", authorization.CapabilityFindingsRead, scope); err != nil || !allowed {
			http.NotFound(w, r)
			return
		}
		target := Target{Cluster: source.Cluster, Namespace: source.Namespace}
		status := "ready"
		list := []Document{}
		if source.Namespace != "" && a.resolve != nil {
			actual, resolveErr := a.currentTarget(ctx, source.Cluster, source.Namespace)
			if resolveErr != nil {
				http.Error(w, "无法解析诊断范围，请重试", 503)
				return
			}
			if actual.Environment != "" {
				target = actual
				values := url.Values{"q": {safe.Problem + " " + safe.Details}, "resourceType": {safe.Resource.Kind}}
				matchFinding := true
				if keyword := strings.TrimSpace(r.URL.Query().Get("q")); keyword != "" {
					if len(keyword) > 512 {
						http.Error(w, "搜索词过长", 400)
						return
					}
					values = url.Values{"q": {keyword}}
					matchFinding = false
				}
				if list, _, err = a.searchDocuments(ctx, p, values, matchFinding, &target); err != nil {
					http.Error(w, "无法获取相关知识，请重试", 503)
					return
				}
			} else {
				status = "unresolved"
			}
		} else {
			status = "unresolved"
		}
		list = list[:min(3, len(list))]
		for i := range list {
			list[i].Body = ""
			list[i].Metadata.Sections = nil
		}
		if preview {
			adminhttp.WriteJSON(w, map[string]any{"items": list, "links": []string{}, "status": status, "canDraft": false, "canLink": false})
			return
		}
		links, err := a.findingLinks(ctx, p, key)
		if err != nil {
			http.Error(w, "无法加载知识关联", 503)
			return
		}
		adminhttp.WriteJSON(w, map[string]any{"items": list, "links": links, "status": status, "canDraft": conclusion != "" && a.canChangeFinding(ctx, p, source, "draft"), "canLink": a.canChangeFinding(ctx, p, source, "link")})
		return
	}
	if r.Method != http.MethodPost {
		w.WriteHeader(405)
		return
	}
	var input struct {
		Action       string `json:"action"`
		Revision     int    `json:"reviewRevision"`
		KnowledgeID  string `json:"knowledgeId"`
		WikiRevision int    `json:"wikiRevision"`
	}
	if !adminhttp.Decode(w, r, &input) || input.Revision < 1 {
		http.Error(w, "请先保存事件结论", 400)
		return
	}
	if input.Action != "draft" && input.Action != "link" {
		http.Error(w, "未知的沉淀操作", 400)
		return
	}
	if !a.canChangeFinding(ctx, p, source, input.Action) {
		http.Error(w, "无权维护此范围", 403)
		return
	}
	if input.Action == "draft" && conclusion == "" {
		http.Error(w, "需要已验证的处置记录", 409)
		return
	}
	if source.Revision != input.Revision {
		http.Error(w, "事件结论已更新，请重新加载", 409)
		return
	}

	switch input.Action {
	case "draft":
		a.draftFinding(w, r, p, safe, key, source, conclusion)
	case "link":
		a.linkFinding(w, r, p, key, source, input.KnowledgeID, input.WikiRevision)
	default:
		http.Error(w, "未知的沉淀操作", 400)
	}
}

func (a *Service) canChangeFinding(ctx context.Context, p identity.Principal, src FindingSource, action string) bool {
	if src.Namespace == "" {
		return permissions.IsAdministrator(p)
	}
	scope := authorization.NamespaceScope(src.Cluster, src.Namespace)
	allowed, err := a.permit(ctx, p, "diagnosis.related."+action, authorization.CapabilityWikiPublish, scope)
	if err != nil || !allowed {
		return false
	}
	if action == "link" {
		return true
	}
	allowed, err = a.permit(ctx, p, "knowledge.candidate.create", authorization.CapabilityWikiPublish, scope)
	return err == nil && allowed
}

func (a *Service) draftFinding(w http.ResponseWriter, r *http.Request, p identity.Principal, item finding.Finding, key string, source FindingSource, conclusion string) {
	ctx := r.Context()
	digest := sha256.Sum256([]byte("finding\x00" + key))
	id := hex.EncodeToString(digest[:])
	base, err := LoadDocument(ctx, a.store.DB, id)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		http.Error(w, "无法读取知识版本", 503)
		return
	}
	candidateBase := base.Revision
	if previous := base.Metadata.Finding; !base.Withdrawn && previous != nil && previous.Revision == source.Revision {
		candidateBase--
	}
	candidateKey := sha256.Sum256([]byte(id + "\x00" + strconv.Itoa(source.Revision) + "\x00" + strconv.Itoa(candidateBase)))
	doc := Document{Cluster: source.Cluster, Namespace: source.Namespace, DocumentType: "故障复盘", Title: "故障复盘：" + item.Resource.Kind + " " + item.Resource.Name,
		Metadata: Metadata{ResourceType: item.Resource.Kind, Finding: &source, Sections: map[string]string{
			"impact": strings.TrimSpace(item.CreatedAt + " " + item.Problem), "conclusion": conclusion,
		}}}
	doc, err = draftDocument(doc)
	if err != nil {
		http.Error(w, "无法生成草稿", 400)
		return
	}
	c := Candidate{ID: hex.EncodeToString(candidateKey[:]), KnowledgeID: id, Owner: Owner(p), Status: draftStatus, Version: 1, BaseRevision: base.Revision, Document: doc}
	tx, err := a.store.BeginTx(ctx, nil)
	if err != nil {
		http.Error(w, "无法保存草稿", 503)
		return
	}
	defer tx.Rollback()
	if !currentRevision(ctx, tx, key, source.Revision) {
		http.Error(w, "事件结论已更新，请刷新", 409)
		return
	}
	if err := insertCandidate(ctx, tx, c); err != nil || tx.Commit() != nil {
		http.Error(w, "无法保存草稿", 503)
		return
	}
	c, err = readCandidate(a.store.QueryRowContext(ctx, candidateQuery+" WHERE id=?", c.ID))
	if err != nil {
		http.Error(w, "无法读取草稿", 503)
		return
	}
	adminhttp.WriteJSON(w, c)
}

func (a *Service) linkFinding(w http.ResponseWriter, r *http.Request, p identity.Principal, key string, source FindingSource, id string, wikiRevision int) {
	ctx := r.Context()
	doc, err := LoadDocument(ctx, a.store.DB, id)
	if err != nil || doc.DocumentType != "排障手册" {
		http.NotFound(w, r)
		return
	}
	target := Target{Cluster: source.Cluster, Namespace: source.Namespace}
	if ok, err := a.canRead(withWikiOperation(ctx, "knowledge.document.version", authorization.CapabilityWikiRead), p, doc, &target, false); err != nil || !ok {
		http.NotFound(w, r)
		return
	}
	tx, err := a.store.BeginTx(ctx, nil)
	if err != nil {
		http.Error(w, "无法关联知识", 503)
		return
	}
	defer tx.Rollback()
	saved, err := LoadDocument(ctx, tx, id)
	if err != nil || saved.Withdrawn || saved.Revision != wikiRevision || !currentRevision(ctx, tx, key, source.Revision) {
		http.Error(w, "事件结论或知识版本已更新，请重新加载", 409)
		return
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO wiki_finding_links VALUES(?,?,?,?,?,?,?) ON CONFLICT DO NOTHING`,
		key, id, wikiRevision, source.Revision, source.Cluster, source.Namespace, source.ID); err != nil {
		http.Error(w, "无法关联知识", 503)
		return
	}
	out := findingLink{KnowledgeID: id, Title: doc.Title, FindingSource: source}
	if err := tx.QueryRowContext(ctx, "SELECT wiki_revision,review_revision FROM wiki_finding_links WHERE finding_key=? AND knowledge_id=?", key, id).
		Scan(&out.WikiRevision, &out.Revision); err != nil || tx.Commit() != nil {
		http.Error(w, "无法关联知识", 503)
		return
	}
	adminhttp.WriteJSON(w, out)
}

func (a *Service) findingLinks(ctx context.Context, p identity.Principal, key string) ([]findingLink, error) {
	rows, err := a.store.QueryContext(ctx, "SELECT knowledge_id,wiki_revision,review_revision,cluster,namespace,finding_id FROM wiki_finding_links WHERE finding_key=? ORDER BY knowledge_id", key)
	if err != nil {
		return nil, err
	}
	out, err := readLinks(rows)
	if err != nil {
		return nil, err
	}
	filtered := []findingLink{}
	for _, link := range out {
		doc, err := LoadDocument(ctx, a.store.DB, link.KnowledgeID)
		if err != nil {
			continue
		}
		target := Target{Cluster: link.Cluster, Namespace: link.Namespace}
		if ok, err := a.canRead(withWikiOperation(ctx, "knowledge.document.version", authorization.CapabilityWikiRead), p, doc, &target, false); err == nil && ok {
			link.Title = doc.Title
			link.ArchiveAvailable = a.hasArchivedRevision(ctx, link.FindingSource)
			filtered = append(filtered, link)
		}
	}
	return filtered, nil
}

func readLinks(rows *sql.Rows) ([]findingLink, error) {
	defer rows.Close()
	var out []findingLink
	for rows.Next() {
		var link findingLink
		if err := rows.Scan(&link.KnowledgeID, &link.WikiRevision, &link.Revision, &link.Cluster, &link.Namespace, &link.ID); err != nil {
			return nil, err
		}
		out = append(out, link)
	}
	return out, rows.Err()
}

func (a *Service) knowledgeLinks(ctx context.Context, p identity.Principal, id string) ([]findingLink, error) {
	rows, err := a.store.QueryContext(ctx, "SELECT knowledge_id,wiki_revision,review_revision,cluster,namespace,finding_id FROM wiki_finding_links WHERE knowledge_id=? ORDER BY finding_id,cluster", id)
	if err != nil {
		return nil, err
	}
	out, err := readLinks(rows)
	if err != nil {
		return nil, err
	}
	filtered := []findingLink{}
	for _, link := range out {
		if ok, err := a.findingAllowed(ctx, p, link.FindingSource); err == nil && ok {
			filtered = append(filtered, link)
		}
	}
	return filtered, nil
}
