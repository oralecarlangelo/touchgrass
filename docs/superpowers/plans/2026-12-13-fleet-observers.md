# Mixed runtime observers
> **Last updated:** 2026-12-13 (implementation sequence and checks). **Status:** Proposal.

1. Extend internal/service/machines.go with bounded optional component checks and a 30-sample in-memory history per host. Sample during inventory refresh. Preserve old machine files, ignore invalid measurements and never infer power state. Add an independent reporter for configured systemd, Docker and network checks. Exercise stale and duplicate reports.
2. Render host detail and separate checks in Fleet. Link the authorized service overview to its host and explain the evidence. Disable external environment editing at the resolver. Keep Docker operation paths intact. Verify scope and old UI fixtures.
3. Extend scripts/fleet/report.py with optional Deployment → ReplicaSet → Pod ownership, container readiness and restart counts. Keep the v1 report and HPA-only mode. Make logs opt-in with a bounded sanitized preview and a separate local operator command. Test against the disposable namespace without cloud changes.
4. Validate Go, web and guide builds. Back up the previous collector and reporters, verify checksums and deploy to the private development environment. Compare consecutive observations and the pilot report. Document rollback. Leave scaling decisions to Kubernetes and VM power actions to operators.
