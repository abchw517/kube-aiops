package incident

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"
	"time"
)

// Deployment-controlled field projection. There is deliberately no expression,
// URL, query language or arbitrary constant in the mapping.
type mcpProfile struct {
	Provider   string            `json:"provider"`
	Arguments  map[string]string `json:"arguments"`
	Result     map[string]string `json:"result"`
	TimeFormat string            `json:"timeFormat,omitempty"`
}

var fieldName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]{0,62}$`)
var mcpProviders = map[string]string{"aliyun": "阿里云", "kunpeng": "鲲鹏", "cmdb": "CMDB", "database": "数据库", "middleware": "中间件", "custom": "自定义"}

func (p *mcpProfile) valid() bool {
	if p == nil {
		return true
	}
	if mcpProviders[p.Provider] == "" || len(p.Arguments) == 0 || len(p.Arguments) > 12 || len(p.Result) != 7 {
		return false
	}
	if p.TimeFormat != "" && p.TimeFormat != "rfc3339" && p.TimeFormat != "unix" && p.TimeFormat != "unixMillis" {
		return false
	}
	fields := argumentFields(Incident{})
	for remote, local := range p.Arguments {
		if _, ok := fields[local]; !ok || !fieldName.MatchString(remote) {
			return false
		}
	}
	for _, key := range []string{"environmentId", "businessId", "clusterId", "namespace", "resourceId", "observedAt", "value"} {
		parts := strings.Split(p.Result[key], ".")
		if len(parts) > 8 {
			return false
		}
		for _, part := range parts {
			if !fieldName.MatchString(part) {
				return false
			}
		}
	}
	return true
}

func argumentFields(i Incident) map[string]any {
	return map[string]any{"environmentId": i.Scope.EnvironmentID, "businessId": i.Scope.BusinessID, "clusterId": i.Scope.ClusterID, "namespace": i.Scope.Namespace, "resourceId": i.ResourceID, "kind": i.Resource.Kind, "name": i.Resource.Name, "anchor": i.AnchorAt, "anchorMillis": i.AnchorAt.UnixMilli()}
}
func (p *mcpProfile) arguments(i Incident) map[string]any {
	if p == nil {
		return map[string]any{"scope": i.Scope, "resourceId": i.ResourceID, "resource": i.Resource, "anchor": i.AnchorAt}
	}
	out := map[string]any{}
	fields := argumentFields(i)
	for k, v := range p.Arguments {
		out[k] = fields[v]
	}
	return out
}

// A remote result must independently identify its scope and resource. Never
// fill missing identity fields from the outbound arguments.
func (p *mcpProfile) normalize(data []byte, metric string) ([]byte, error) {
	if len(data) > 65536 || !json.Valid(data) {
		return nil, invalidConfig
	}
	var doc map[string]any
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if dec.Decode(&doc) != nil {
		return nil, invalidConfig
	}
	scope := map[string]any{}
	out := map[string]any{"metric": metric, "scope": scope}
	for name, path := range p.Result {
		var value any = doc
		for _, k := range strings.Split(path, ".") {
			obj, _ := value.(map[string]any)
			value = obj[k]
		}
		if value == nil {
			return nil, invalidConfig
		}
		switch name {
		case "value", "resourceId":
			out[name] = value
		case "observedAt":
			if p.TimeFormat == "unix" || p.TimeFormat == "unixMillis" {
				n, ok := value.(json.Number)
				if !ok {
					return nil, invalidConfig
				}
				ts, e := n.Int64()
				if e != nil || ts <= 0 {
					return nil, invalidConfig
				}
				if p.TimeFormat == "unixMillis" {
					value = time.UnixMilli(ts).UTC()
				} else {
					value = time.Unix(ts, 0).UTC()
				}
			}
			out[name] = value
		default:
			scope[name] = value
		}
	}
	return json.Marshal(out)
}
