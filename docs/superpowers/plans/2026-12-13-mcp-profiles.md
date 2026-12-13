# Multi-system MCP profiles implementation plan
> **Last updated:** 2026-12-13 (implemented and verified named profiles). **Status:** Current.

**Goal** — An operator can open two repositories at once, identify the grant each uses and diagnose one system without contacting another with its credential.

**Architecture** — Bind one bridge process to one explicit local profile. Use separate private tunnels for separate instances and separate grants for different systems or environments on a shared instance. Keep authorization on the server.

**Tech stack** — Go stdio bridge, private Unix sockets, Touchgrass HTTP and SQLite, React console and project-level MCP configuration.

**Design basis** — [Private developer access](../../adr/0018-private-developer-access.md) and the [access guide](../../../docs-site/access.md). The checked tasks below record the implemented scope.

## Legacy behavior and constraints

The unnamed bridge reads one grant and one socket under ~/.config/touchgrass. The opaque bearer token and grant ID are generated independently. The console knows label, subject, environment, scopes, expiry and services. The legacy check confirms a connection without an installation pin. A project tool allowlist limits the available calls but cannot select credentials.

Retain existing SDK ingestion keys, grant lifetimes, server checks, redaction and audit. No cross-instance aggregation, automatic credential search, global active profile, new public endpoint or authority to apply changes. Profile selection is routing convenience, not a sandbox against other processes running as the same OS user.

## TG-PROFILE-01 · Local routing and compatibility

- [x] In cmd/touchgrass-mcp/main.go and internal/mcp/bridge.go add --profile NAME and --list-profiles. Accept only short lowercase ASCII slugs with digits and internal hyphens, up to 32 characters. Reject empty explicit values, traversal, duplicate flags, unexpected arguments and unsafe paths. Bind the profile at startup. Tool input cannot override it.
- [x] Resolve named profiles under ~/.config/touchgrass/profiles/NAME/ with grant, tools.sock and non-secret profile.json. Verify owner, file kinds, parent permissions, symlinks, 0700 directories, 0600 credentials and platform socket length. Listing is offline, reads metadata only and labels unverified information. No token fragments.
- [x] Preserve the unnamed legacy path for existing clients. An explicit missing or invalid profile must fail without trying legacy credentials. Show migration guidance on stderr only. Check concurrent clients with two isolated fixtures, the legacy path and invalid names.

## TG-PROFILE-02 · Verify pairing and identity

- [x] In internal/http/developer.go and internal/service/developer_tools.go expose a stable random installation identifier on the private listener only. Persist it with the existing store in internal/store/developer_grants.go. Document independent IDs for cloned installations and continuity for restores. Show it to authorized console operators for out-of-band pairing.
- [x] Require a trusted operator-configured tunnel with verified host identity. Before sending a bearer token compare the pinned installation ID on the same connection that will carry the authenticated request. Fail on reconnect or mismatch. A public identifier alone cannot authenticate a malicious endpoint. Never send tokens to a URL provided by a repository or tool call.
- [x] Add a private authenticated identity read using the current grant checks. Return only the caller’s grant ID, label, environment, allowed service IDs, capabilities and expiry. Compare with the paired grant ID, environment and permitted scope before a tool runs. Recheck on credential change. Reject a wider grant or a different service set pending explicit re-pairing. Keep expired and revoked credentials denied.
- [x] Extend --check to distinguish missing profile, tunnel failure, wrong instance, denied grant and scope mismatch. Show verified metadata and UTC expiry on success. Expose the same safe context in list_services without breaking existing response shapes. Verify a swapped socket receives no bearer token and a swapped same-instance grant yields no logs. Include duplicate service names across instances.

## TG-PROFILE-03 · Connect and maintain

- [x] In web/src/components/DeveloperAccess.tsx show installation, grant label and ID, environment, service count, permissions, expiry and last use. Generate a secret-free project snippet with a unique server name and explicit profile. Keep one-time credential handoff separate from copyable configuration. Document the flow in docs-site/access.md after verification.
- [x] Support explicit private pairing via hidden input, atomic writes and validation before activation. Handle interrupted installation, rotation, replacement before expiry and revocation. Rotation preserves expiry. Use replacement grants for renewal. Keep the prior profile usable until a replacement is verified where the server permits overlap.
- [x] In the deployment repository update its tunnel launcher and trusted local MCP config together. Example server touchgrass_example_dev runs touchgrass-mcp with args ["--profile", "example-dev"] and only list_services, search_logs, summarize_logs and get_trace. Keep one server per project by default. For intentional multi-system sessions require a named target before reads. Never guess from similar labels.
- [x] Pilot with one development system and an isolated second instance. Verify concurrent service listings, disjoint logs, offline behavior, wrong-account failures, rotation isolation and audit attribution. Check that no credential reaches logs, generated snippets or git. Run affected Go tests, lint, web verification and the docs build. Record only redacted results.

## Release and rollback

Ship private server support first, then the bridge and console, then opt in each project individually. Older servers continue through the legacy path until upgraded. For rollback stop only the affected named tunnel and restore that project's known matching legacy configuration after verifying identity. Never overwrite a legacy grant used by another project. A failed identity check blocks access until explicitly repaired.

## Validation record

- Server and CLI changes are in fe932d6 and 710ef5a. Migration 0034 ran on a SQLite backup and then on the private development collector. The prior binary recognized the migrated copy with no pending migrations. A restart retained the installation ID in the HTTP fixture. No additional live grants were issued.
- The named client verified eight healthy streams from four hosts. The original binary and the new unnamed client passed their connection checks. Codex discovered only the four selected tools. Service listing, log search, a summary and an empty trace query succeeded. The operator's project entry is intentionally local.
- Two concurrent fixture sockets used the same service name. Their results remained separate. Wrong installation, disconnect, changed rights and swapped credentials failed closed. A disposable HTTP collector accepted pairing over stdin and returned a seeded signal. Rotation denied the old token, replacement succeeded, revocation denied access and history attributed the log read to its grant. This ran alongside read-only development access.
- Review found that interrupted pairing could block retries and the issuance dialog omitted the full ID. A regression check reproduced the stale binding before the fix. Re-pairing now writes the selected credential in a private grant ID directory, atomically publishes profile.json and removes the retired local copy. Restart clients after replacing a grant. See [setup and rollback](../../../docs-site/access.md#named-profiles-for-multiple-systems).
- Go tests, vet, affected race tests, changed-code lint, web verification and build, 215 web tests (one skipped), OpenAPI verification and docs build passed. A 390-pixel browser check confirmed invalid name rejection and a secret-free project snippet without horizontal overflow. No public package or production deployment was part of the pilot.
