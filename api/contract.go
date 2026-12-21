// Package apicontract embeds the canonical API contract into the serving binary.
package apicontract

import _ "embed"

//go:embed openapi.yaml
var OpenAPI []byte
