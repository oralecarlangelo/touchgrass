# Touchgrass developer access implementation plan and task tracker
> **Last updated:** 2026-12-13 (completed development pilot and isolated review drill). **Status:** Current.

[Scope and developer journeys](../specs/2026-12-13-mcp-developer-access.md) · Epic TG-MCP · Development only

**Goal** — Debug an authorized service from Codex, then prepare and verify an environment change through its owner. Preserve SDK ingest, console sessions, machine reporting and external deployment ownership.

**Tracking** — 13 of 13 complete within the approved pilot. [Verification and exceptions](../evidence/2026-12-13-mcp-developer-access.md). The development grant permits log debugging only. The external change and rollback drill used a disposable service. No production deployment.

## Phase 0 — Baseline and decisions

- [x] **TG-MCP-00 · Product** — Inspect signed-in API Keys and trace log sources, capabilities and external environment ownership. Evidence in the [baseline](../specs/2026-12-13-mcp-developer-access.md) and [route table](../../../internal/http/routes.go) at d018046.
- [x] **TG-MCP-01 · Platform · after 00** — Record an ADR in docs/adr for local stdio, isolation from the public proxy, grant lifetime, audit retention and credential storage. Map each pilot service to its owner, environment, log source and configuration phase. Confirm the tunnel can reach a dedicated private listener without changing current console access. Capture a timed manual investigation and a sanitized expected result. Gate on operator review of the map and rights. [Evidence](../evidence/2026-12-13-mcp-developer-access.md#gate-a).

## Phase 1 — Developer access in API Keys

- [x] **TG-MCP-02 · Backend · after 01** — Add the next numbered SQLite migration and internal/store/developer_grants.go. Persist opaque ID, verifier, label, subject, issuer, explicit service/environment bindings, capabilities, expiry, last use, rotation lineage and revocation. Keep [SDK storage](../../../internal/store/keys.go) unchanged. Verify migration on a copy, restart persistence, expiry at the boundary, rotation invalidating the predecessor and old binary startup. [Evidence](../evidence/2026-12-13-mcp-developer-access.md#gate-a).
- [x] **TG-MCP-03 · Backend · after 02** — Extend internal/authz/capability.go, policy.go and internal/http/routes.go. Add session-only management routes under /api/developer-grants for list, create, rotate and revoke. Separate management from SDK KeysManage. Restrict issuance to delegable rights held by both issuer and subject. Add a dedicated tool authorization path and bounded per-grant rate limits. Verify revoked, disabled, downgraded and wrong-service principals fail on the next call. Confirm SDK keys and admin cookies cannot authorize tool calls. [Evidence](../evidence/2026-12-13-mcp-developer-access.md#gate-a).
- [x] **TG-MCP-04 · Web · after 03** — Extend web/src/components/KeysScreen.tsx and add DeveloperAccess.tsx. Show service bindings, purpose, owner, last use, expiry and status. Include a scope preview, one-time pairing, confirmation and audit link. Handle service switches, pending responses, empty lists, expired grants, denied actions and retries. Verify keyboard access and existing create, sample, Node help and revoke flows with disposable identities. [Evidence](../evidence/2026-12-13-mcp-developer-access.md#gate-a).

**Gate A** — Demonstrate independent SDK and developer credential lifecycles using two users and two generic services. Disable developer access and prove SDK reception continues.

## Phase 2 — Read-only debugging pilot

- [x] **TG-MCP-05 · Backend · after 03** — Add internal/service/developer_logs.go over internal/store/sdk_logs.go and logs.go. Share search semantics with internal/http/logs.go. Scope before querying or aggregating. Expose only the following proposed tools through the private API. [Evidence](../evidence/2026-12-13-mcp-developer-access.md#gate-b).

| Tool | Accepted inputs | Expected output |
|---|---|---|
| list_services | Optional environment within the grant | Authorized IDs, source availability, ownership and health freshness |
| search_logs | One service, source, UTC bounds, level, event, optional trace and cursor | Sanitized structured rows, coverage, truncation and opaque continuation |
| summarize_logs | Same service and time filters | Counts by approved category, level and status, plus observed window |
| get_trace | Explicit authorized service IDs, trace ID and bounds | Ordered sanitized matches with source and timestamp, or insufficient evidence |

  Default to 15 minutes and 50 rows. Cap each request at 24 hours, 200 rows and 64 KiB. Bind continuation to filters and grant. Test equal timestamps, stale cursors, absent traces, unavailable Docker, filtered totals, context cancellation, redaction and instruction-like content. Keep raw container text disabled until an approved sanitizer exists.
- [x] **TG-MCP-06 · Tooling · after 05** — Add cmd/touchgrass-mcp and internal/mcp. Select a maintained compatible SDK, pin it and implement initialize, tools/list and tools/call. Read the grant from protected local storage, keep stdout protocol-only and redact stderr. Support timeout, cancellation, explicit retry guidance and a connection check. Verify with a real Codex client, disconnected tunnel and expired grant. No arbitrary paths, commands, SQL or generic HTTP tool. [Evidence](../evidence/2026-12-13-mcp-developer-access.md#gate-b).
- [x] **TG-MCP-07 · Web and operator · after 04, 06** — Add a Connect MCP panel with a credential-free configuration snippet, tunnel prerequisites, effective scopes, test connection and revoke instructions. Pilot one development service, then explicitly select dashboard and demo API. Compare counts against Application logs over identical fixed bounds, validate links and repeat without re-pairing. Record elapsed time and number of manual steps. Confirm a service outside the grant contributes no results. [Evidence](../evidence/2026-12-13-mcp-developer-access.md#gate-b).

**Gate B · first usable release** — A developer can answer the incident example from Codex with verifiable timestamps and no pasted logs. Capture before/after timings, denied access, revocation and unaffected ingestion. Ship this increment independently of configuration work.

## Phase 3 — Environment discovery and requests

- [x] **TG-MCP-08 · Platform · after 07** — Define an opt-in names-only manifest and separate observed inventory with revision, source, phase and timestamp. Implement get_env_status in internal/service and internal/mcp under env.read_keys plus grant scope. Use approved names only. For managed services reuse authorized metadata. For externally managed services consume a separately published filtered report. Never collect a raw environment dump. Verify fresh missing versus stale, unavailable, unapproved and wrong-environment cases. [Evidence](../evidence/2026-12-13-mcp-developer-access.md#gate-c).
- [x] **TG-MCP-09 · Backend · after 08** — Implement propose_env_change and get_change_status with dedicated proposal permission and persistent records. Accept service, environment, approved name, classification, reason code, expected revision and idempotency key. Permit only create or update requests. No value fields. Return request ID, impact and review link. Verify duplicate submissions, stale revisions, denial and cancellation. Leave Env.resolve and the existing reveal, stage, apply and rollback protections intact. [Evidence](../evidence/2026-12-13-mcp-developer-access.md#gate-c).
- [x] **TG-MCP-10 · Web and operator · after 09** — Extend web/src/components/EnvironmentScreen.tsx with an owner queue and metadata diff. Track requested → reviewed → applied externally → verified, plus rejected, superseded and rolled back. Require a different authorized reviewer and recheck the revision. Link external evidence without private payloads. Exercise a harmless development variable through the approved owner workflow, including rollback and readback. Verify a frontend build-time setting requires a rebuild and a worker setting needs a functional job check. [Evidence](../evidence/2026-12-13-mcp-developer-access.md#gate-c).

**Gate C** — A missing variable can be requested, reviewed, verified and reversed without exposing its value to MCP. Unsupported owners remain explicitly unavailable. No service changes on proposal creation.

## Phase 4 — Release and recovery

- [x] **TG-MCP-11 · QA · after 07 for B, after 10 for C** — In Touchgrass run make vet, make lint, make test, make test-race and make build plus web verification and the docs build. Exercise single-host multi-container, standalone systemd, multi-VM and Kubernetes observer fixtures. Verify existing API clients, legacy SDK keys, disabled features, partial outages and current console access modes. Use synthetic data. In the pilot project run existing checks and manual smoke checks only while its test pause applies. [Evidence](../evidence/2026-12-13-mcp-developer-access.md#release-checks).
- [x] **TG-MCP-12 · Release owner · after 11 per gate** — Publish setup, troubleshooting, rotation and recovery instructions in Touchgrass docs and the deployment runbook. Back up collector, configuration and SQLite. Enable per pilot grant only. Check all eight existing streams and four reports before and after, verify no public tool route and record evidence for each gate. Mark complete only after both B and C pass. [Evidence](../evidence/2026-12-13-mcp-developer-access.md#release-checks).

**Stop and rollback** — On cross-service disclosure, unsafe output, lost ingestion or unapproved changes, disable the affected tool group, revoke pilot grants and stop the local bridge. Preserve audit records. Restore the prior binary and configuration if necessary. Keep additive tables unless a reviewed data recovery is required. The deployment owner reverses any applied configuration using the saved revision. Recheck sign-in, SDK delivery, health and the affected business operation before resuming.
