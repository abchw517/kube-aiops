package kubernetes

import (
	"context"
	"sort"

	"github.com/abchw517/kube-aiops/api/internal/diagnosis/finding"
)

// Compatibility methods for the shared backend interface. No live Result access.
func (*Client) ListFindings(context.Context, finding.Query) (finding.Page, error) {
	return finding.Page{}, &APIError{StatusCode: 410}
}
func (*Client) GetFinding(context.Context, string) (finding.Finding, error) {
	return finding.Finding{}, &APIError{StatusCode: 410}
}
func (*Client) SummarizeFindings(context.Context, finding.Filter) (finding.Summary, error) {
	return finding.Summary{}, &APIError{StatusCode: 410}
}
func PageFindings(items []finding.Finding, query finding.Query) (finding.Page, error) {
	limit, err := finding.NormalizeLimit(query.Limit)
	if err != nil {
		return finding.Page{}, err
	}
	cursor, err := finding.DecodeCursor(query.Continue)
	if err != nil {
		return finding.Page{}, err
	}

	start := cursorStart(items, cursor)
	end := start + limit
	if end > len(items) {
		end = len(items)
	}

	// Always allocate the collection, including the zero-length case, so the
	// public JSON contract is stable (`items: []`) instead of switching to
	// `items: null` when a filter has no matches.
	pageItems := make([]finding.Finding, end-start)
	copy(pageItems, items[start:end])

	next := ""
	if end < len(items) && len(pageItems) > 0 {
		next = finding.EncodeCursor(pageItems[len(pageItems)-1])
	}

	return finding.Page{
		Items: pageItems,
		Pagination: finding.Pagination{
			Limit:    limit,
			Continue: next,
		},
	}, nil
}

func SummarizeFindings(items []finding.Finding) finding.Summary {
	summary := finding.Summary{
		Total: len(items),
		BySeverity: map[string]int{
			finding.SeverityCritical: 0,
			finding.SeverityWarning:  0,
			finding.SeverityInfo:     0,
		},
		ByKind:      map[string]int{},
		ByNamespace: map[string]int{},
	}
	for _, item := range items {
		summary.BySeverity[item.Severity]++
		if item.Resource.Kind != "" {
			summary.ByKind[item.Resource.Kind]++
		}
		if item.Namespace != "" {
			summary.ByNamespace[item.Namespace]++
		}
	}
	return summary
}

func FilterFindings(source []finding.Finding, filter finding.Filter) ([]finding.Finding, error) {
	items := make([]finding.Finding, 0, len(source))
	for _, item := range source {
		if !finding.Matches(item, filter) {
			continue
		}
		if filter.Visible != nil {
			visible, err := filter.Visible(item)
			if err != nil {
				return nil, err
			}
			if !visible {
				continue
			}
		}
		items = append(items, item)
	}

	SortFindings(items)
	return items, nil
}

// SortFindings 保持时间、诊断 ID 和实例的稳定顺序。
func SortFindings(items []finding.Finding) {
	sort.Slice(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if a.CreatedAt != b.CreatedAt {
			return a.CreatedAt > b.CreatedAt
		}
		if a.ID != b.ID {
			return a.ID < b.ID
		}
		return a.Cluster < b.Cluster
	})
}

func cursorStart(items []finding.Finding, cursor *finding.Cursor) int {
	if cursor == nil {
		return 0
	}
	for i, item := range items {
		if item.CreatedAt < cursor.CreatedAt ||
			(item.CreatedAt == cursor.CreatedAt && (item.ID > cursor.ID ||
				(item.ID == cursor.ID && cursor.Cluster != "" && item.Cluster > cursor.Cluster))) {
			return i
		}
	}
	return len(items)
}
