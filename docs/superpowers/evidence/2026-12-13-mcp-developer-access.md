# Developer access release evidence
> **Last updated:** 2026-12-13 (development pilot and disposable rollback). **Status:** Current.

The approved boundary is live log debugging only. Environment requests were exercised against an isolated worker process. No production rollout or live configuration write is implied.

## Gate A

- TG-MCP-01 through 04 — [ADR-0018](../../adr/0018-private-developer-access.md). The deployment overlay for the private pilot lists eight service IDs and owners. Each uses the SDK source. Configuration publication is disabled for this pilot.
- Rehearsed 0033 on a SQLite online backup. Quick check passed, eight services remained and both binaries reported no pending migrations after application. Existing SDK storage stayed independent. Generic fixture tests cover rotation, expiry at the boundary, deletion, user downgrade and service scope.
- Verified one-service read, denial for another service, immediate rotation invalidation, replacement use and revocation on the live development collector. Revoked both pilot grants. Retained one seven-day grant for log debugging. No environment metadata or proposal rights. Rechecked Grants, Connect MCP, Requests, History and the new grant form in an authenticated browser. No horizontal overflow at 390 pixels.

## Gate B

- TG-MCP-05 through 07 — Codex CLI 0.177.4 discovered seven tools in isolation. The pilot project enables only four. A real client session listed eight healthy services across four reports and retrieved dashboard counts and demo API rows. A private query found at least one stored row per service. Latest worker and realtime records were older than the most recent health checks. The public tool POST returned 405 and unauthenticated grant management returned 401.
- For one fixed 15-minute interval the authenticated console API and two private summary runs each returned 25 dashboard and 25 demo API records. Query times were 0.49, 0.38 and 0.23 seconds respectively. These are smoke observations, not a benchmark of human debugging time. Repeat investigation required no re-pairing, manual log export, or interactive shell. Checked combined level filters, absent trace, continuation, rejection of a reused cursor on a different service and a denied environment read and proposal.
- The local bridge uses a private socket through IAP. The web console cannot test a socket on the operator Mac. Use `touchgrass-mcp --check` there and check the grant’s last use in the console.

## Gate C

- TG-MCP-08 through 10 — TestDeveloperExternalReview ran a disposable process with a clean environment, verified baseline output, enabled FEATURE_PREVIEW through the fixture owner and checked the changed output. A second account reviewed the request. The fixture rejected stale inventory, self-review, invalid transitions and an unchanged revision. It ran the baseline process again after rollback and published fresh evidence. No environment value entered the proposal. Runtime changes require an external restart and public build settings require rebuilding. The owner publishes a names-only inventory even for managed installations.
- Review findings led to isolation of listener startup failures, grant retirement on service deletion, independent source watermarks, SDK level normalization, cursor age measured from issuance, and binding verification and rollback to applied evidence.

## Release checks

- TG-MCP-11 and 12 — Go vet, affected tests, full Go tests, race tests, changed-code lint, CI correctness/security lint, web verification, web tests (215 passed, one skipped), web build, OpenAPI validation, docs build and Linux amd64 build passed. Repository-wide make lint still reports 736 findings. The two CI lint gates reported zero. Compatibility evidence for Docker and Kubernetes comes from fixtures, with live multi-VM evidence from development.
- The first 25-second readiness window ended before systemd finished startup. Rollback restored the earlier collector. The successful retry allowed 90 seconds. Best-effort events during these restarts could be missing. The previous unit, binary and SQLite backup remain on the operator host. Use [the recovery instructions](../../../docs-site/access.md#developer-grants-and-local-mcp) and the deployment overlay runbook. Keep the current database when reverting.
