# ADR-0018 Private developer access
> **Last updated:** 2026-12-13 (private stdio bridge and external review). **Status:** Current.

Use a local stdio bridge over an operator-owned Unix socket forwarded to a dedicated loopback listener. Keep the public proxy, SDK ingestion credentials and cookie sessions separate. Developer grants have independent verifiers and explicitly named services. Recheck issuer and subject rights at each call. Classify logs before returning them and limit audit history to 30 days. Network access to the private listener alone grants no permissions.

Use the same names-only owner report for VM, container and managed settings. This keeps build and runtime ownership outside the assistant and requires owners to supply current evidence. The review queue records attestations. It cannot deploy or read values. Revisit remote HTTP transport only with a separate identity and proxy design.

See [setup and recovery](../../docs-site/access.md#developer-grants-and-local-mcp).
