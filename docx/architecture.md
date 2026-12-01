# kube-aiops Architecture

## Project Phases

The [project phase index](phase-status.md) tracks delivery status and acceptance evidence. The [Phase 2 correlation design](phase-2-correlation-design.md) describes the verified observability baseline.

## End-to-End Architecture

```text
User / SRE
    |
    v
Web Portal
    |
    | generated TypeScript Client only
    v
Portal Backend API
    |
    +----------------------+--------------------------+
    |                      |                          |
    v                      v                          v
Safe Kubernetes        Finding Model          Phase 2 Correlation
Projection                 ^                         Engine
                           |                          |
                    Result Adapter        +----------+----------------+
                           ^               |          |                |
                           |               v          v                v
                    K8sGPT Result CR   Events     Prometheus      VictoriaLogs
                           ^                                        |
                           |                                        v
                    K8sGPT Engine                             Alertmanager
                           ^
                           |
                    K8sGPT Operator
```

Phase 2 source adapters remain server-side. The browser never talks directly to Kubernetes, Prometheus, VictoriaLogs or Alertmanager.

## HolmesGPT Integration

```mermaid
flowchart TD
    Portal["Web Portal"] --> API["Portal API"]
    API --> Access["Resolve record and check access"]
    Access --> Match["Match source and scope binding"]
    Match --> Holmes["Internal Holmes service"]
    Holmes --> Model["Model endpoint"]
    Holmes --> Tools["Scoped read-only sources"]
    Match --> Legacy["Existing model fallback"]
    Holmes --> View["Validated analysis"]
    Legacy --> View
```

The Portal owns record identity, access checks and response rendering. Zabbix, Alertmanager and Webhook alerts use authorized source records. Finding assessment and incident RCA use structured output and existing evidence validation. Wiki passes only published excerpts visible to the requester and rechecks citations before returning. The fallback applies to existing Finding, RCA and Wiki flows. For health alerts, an engine failure is returned to the caller.

The current health-alert flow uses a synchronous response. Holmes runs as a separate internal service with credentials matched to its deployment scope. See the [Holmes deployment guide](install-deployment.md#部署-holmesgpt).

The Portal configuration workspace manages exact source-to-model bindings, skill approval and model tiers. A third-party provider connection is tested and exported with a Secret reference. Operators deploy it to Holmes, and the Portal validates the loaded aliases before publishing or rolling back the tiers. Webhook production deliveries write normalized alert occurrences to SQLite after source authentication and scope checks. Test deliveries validate a specific configuration revision without entering production totals. The diagnostics read path combines those scoped alerts with existing findings and monitoring sources.

The MCP client can reference a ready Holmes data source or discover approved read-only tools from a registered or allowed third-party endpoint using Streamable HTTP or Legacy SSE. Operators apply instance-level configuration to the target Holmes runtime. The MCP server accepts external clients at `/api/v1/mcp` and exposes only published tools allowed by the scoped token. Evidence drafts are tracked separately from operational connectors. Wiki uses an independent Holmes instance that receives only published excerpts visible to the caller.

See the [development and integration checks](development-standard.md#portal-ai-与告警接入开发联调) and [resource integration design](resource-management/design.md#告警接入和-holmes-数据源).

## Security Composition

Phase 1.4 completed the Portal security boundary:

```text
Request / Correlation Metadata
        ↓
Structured Audit
        ↓
Trusted Authentication contract
        ↓
Deny-by-default Authorization
        ↓
Read-only handler
        ↓
Typed safe projection
        ↓
Typed Sanitizer
        ↓
OpenAPI response
```

Production startup fails closed when mandatory security components are missing. Development compatibility is explicit and cannot silently become the production path.

## Contract Boundary

OpenAPI remains the single external contract source:

```text
api/openapi.yaml
      ↓
tools/openapi/contract.py
      ↓
web/src/api/generated.ts
      ↓
web/src/api/client.ts
      ↓
Portal views
```

Portal code must not define a second copy of Finding, Summary, CorrelationBundle, Cluster, Namespace or error DTOs and must not issue direct handwritten API requests.

## Finding Domain Flow

```text
Route / Filter change
        ↓
Generated KubeAIOpsApiClient
        ├── listClusters
        ├── listNamespaces
        ├── listFindings
        ├── summarizeFindings
        ├── getFinding
        └── Phase 2: getFindingCorrelation
        ↓
Loading / Empty / Partial / Error / Retry state machine
        ↓
Finding List / Summary / Detail / Correlation rendering
```

A render generation counter prevents an older asynchronous response from replacing a newer filter or route result.

## Phase 2 Correlation Boundary

Phase 2 enriches an already-authorized Finding with bounded observability evidence:

```text
Finding
   ↓ resolve real scope
correlations:read authorization
   ↓
Correlation Engine
   ├── Kubernetes EventSource
   ├── Prometheus MetricSource
   ├── VictoriaLogs LogSignalSource
   └── Alertmanager AlertSource
   ↓
Normalize / Budget / Correlate
   ↓
Typed CorrelationBundle
   ↓
Sanitizer / Audit / OpenAPI
```

Phase 2 does not expose arbitrary PromQL, LogsQL, Alertmanager API calls or Kubernetes API passthrough. VictoriaLogs initially produces normalized log fingerprints/counts/time ranges rather than raw log lines.

## Deployment Model

The Portal is built into static assets and served by a non-root Nginx container on port 8080. The production routing model should keep the Portal and Backend behind the same origin, with `/api/` routed to Portal Backend and all other Portal paths routed to the static service.

The static container does not contain Kubernetes credentials and does not communicate with Kubernetes or observability backends directly.

## Phase Boundaries

Currently supported capabilities:

- read-only Kubernetes safe projections
- normalized Finding List / Detail / Summary
- cluster / namespace / severity / kind filtering
- K8sGPT advisory diagnostics
- Phase 1.4 AuthN/AuthZ/Audit/Sanitizer/Production Gates
- Phase 2.1 bounded correlation contract/core
- Phase 2.2 Kubernetes Events correlation
- Phase 2.3 Prometheus metric correlation
- Phase 2.4 VictoriaLogs log classification and Alertmanager evidence
- Phase 2.5 evidence ranking and read-only Finding Detail view

Phase 2 adds only read-only observability correlation.

Not part of Phase 2:

- raw Pod Logs
- Secrets
- raw Kubernetes objects
- raw Result CR
- arbitrary PromQL/LogsQL query editors
- mutation
- RCA Agent
- Runbook execution
- HITL remediation
- Auto Remediation
- arbitrary GVR passthrough
