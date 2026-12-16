package diagnosis

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"github.com/abchw517/kube-aiops/api/internal/diagnosis/finding"
)

func ReviewKey(item finding.Finding) string {
	parts := []any{item.Cluster, item.Namespace, item.ID, item.Resource, item.CreatedAt}
	if item.Cluster != "local" && item.ResultUID != "" {
		parts = []any{item.Cluster, item.ResultUID}
	}
	metadata, _ := json.Marshal(parts)
	return fmt.Sprintf("%x", sha256.Sum256(metadata))
}
