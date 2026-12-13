# Developer access through Touchgrass and MCP
> **Last updated:** 2026-12-13 (deployed baseline and proposed boundaries). **Status:** Proposal.

[Delivery checklist](../plans/2026-12-13-mcp-developer-access.md) · Baseline d018046, v0.10.21-fleet.6

## Outcome

A developer connects Codex once, investigates an incident across authorized services without copying private logs into chat, and prepares a reviewable request for missing configuration. Measure setup and repeat investigation separately. The pilot passes when a second investigation needs no credential re-entry, SSH session for log inspection, manual log export or admin session in the assistant. Record elapsed times before and after using the same synthetic case.

## Evidence and product changes

| Surface | Observed today | Proposed experience |
|---|---|---|
| API keys | Signed-in screen has service selection, SDK sample rate, create, Node SDK help, prefix, creation, last use, status and revoke | Preserve SDK ingest as the default tab. Add **Developer access** with named grants and **Connect MCP** with setup and diagnostics. Explain who can send versus read data. |
| Application logs | [HTTP search](../../../internal/http/logs.go) requires a service and defaults to containers. SDK rows require source=sdk. | Default MCP searches to SDK. Let an operator explicitly select available container logs. Return bounded results with source, time, release when known and a link to the scoped console. |
| Environment | [Resolver](../../../internal/service/env.go) returns ErrEnvNotConfigured for externally managed services. All eight development identities are observe-only. | Show ownership and evidence age. Compare declared requirements with an approved names-only report. Missing evidence means unknown. Let a developer request a change with a review link. |
| Operations | VM actions live on the operator Mac. Kubernetes observers supply selected health data. | No MCP power, shell, deployment, secret reveal, scaling or direct Kubernetes access. Preserve existing controls and sign-in. |

## Proposed workflow

1. A signed-in operator selects a developer, purpose, expiry, environment and explicit services. Default to one service and seven days, with a proposed maximum of 30 days. Preview effective rights and excluded actions. Separate log reading, environment metadata and proposal permissions. No future service is automatically added.
2. The operator pairs a local client once. The setup snippet contains a command and credential reference only. Show connection state, last success, expiry and a safe reason for failures. List, rotate and revoke a grant without touching SDK ingestion. Never redisplay credentials.
3. Example request — “Show the last 15 minutes of dashboard errors and check the demo API around that time.” Return timestamps with timezone, event categories, status counts, coverage and links. Correlate by a shared trace only when present and authorized. Otherwise label temporal overlap as approximate. Browser categories cannot supply stack traces. Empty, unavailable and stale sources must be distinguishable.
4. Example request — “Does the worker require FEATURE_PREVIEW and is it configured?” Show required, present, missing or unknown with evidence revision. For a missing name prepare a proposal for one service and environment. Distinguish build-time settings from runtime settings. Browser-visible settings must be explicitly public. A secret request carries a name and classification only. An operator supplies values separately through the existing approved system.
5. The owner reviews expected revision, impacted processes, rebuild or restart need, verification and rollback. On externally managed targets the owner uses the existing release process. A request remains pending verification until a new report and a service-specific functional check agree. An active process alone cannot prove a setting worked.

## Integration choice

Start with a local stdio server launched by Codex and an authenticated, narrowly scoped API over the existing private tunnel. This reuses the Mac workflow and avoids a new public endpoint. The local server runs without cloud administration rights. Restrict it to a configured origin, refuse redirects and never accept a destination from a tool call. Require an explicit private listener or equivalent isolation from the public console proxy. Do not infer private origin from a loopback peer behind Nginx.

A remote Streamable HTTP service would simplify shared access but needs separate identity, transport and network review. Defer it. A general admin API wrapper would expose unrelated capabilities and is excluded. Keep integration generic across installations. Configure the eight development services in the deployment overlay only.

References — [Codex MCP connections](https://developers.openai.com/codex/mcp/) and [MCP transport specification](https://modelcontextprotocol.io/specification/latest/basic/transports).

## Operating contract

- SDK keys stay ingest-only. Developer grants use a separate namespace and one-way verifier. Require an active user and intersect current user rights, grant, service, environment and action on every call. No ambient session fallback. Reauthorize each page and each referenced resource.
- Treat logs as untrusted data. Project approved fields before serialization. Omit credentials, personal data, raw payloads, arbitrary error strings, URLs with queries and instructions embedded in messages. No model-triggered actions based on log content. Audit principal, grant ID, tool, target, time range, result count, outcome and request ID without recording credentials, query text, logs or proposed values.
- Host and service names, limits and ownership are configuration. Keep SDK ingestion independent of client or tool availability. No new infrastructure spend. Native mobile telemetry, production enablement and automatic environment deployment are outside this milestone.
