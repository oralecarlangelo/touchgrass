# Fleet monitoring and container security

Every container on the daemon is inventoried — running, paused, exited,
created, restarting, or dead — whether Touch Grass manages it or not. The
authoritative inventory reconciles every two minutes by default and also wakes after
Docker lifecycle events. A separate metrics sampler reads `docker stats`
for running containers plus host CPU, memory, disk, and load. Metrics keep
seven days by default (`TOUCHGRASS_RETENTION_METRICS`); stopped containers
remain in inventory with null live metrics instead of disappearing.

No agent or per-container setup is required. Touch Grass uses the Docker API
read-only for list, inspect, top, diff, stats, logs, and events. It does not
start, stop, exec into, quarantine, or mutate monitored containers.

## Managed and observed containers

**Managed** containers belong to a service row — they get deploys, alert
rules, log collection, and a link to their service page. Everything else is
classified explicitly:

- **Unknown**: newly discovered and not yet reviewed.
- **Approved observed**: reviewed with an image/configuration baseline.
- **Ignored**: excluded by an audited, reasoned operator decision, with an
  expiry unless explicitly made non-expiring.
- **Missing expected**: a managed container that should exist but is absent.

Identity is the Docker container ID, not its reusable name. A complete
reconciliation may mark a container absent; a partial Docker failure never
does. Historical lifecycle rows stay queryable after removal.

Promoting an observed container to managed stays a conscious act. The Manage
flow drafts a service from Compose labels and published ports. Review health,
strategy, and routing before creation; security approval does not promote a
container, and promotion does not approve its security baseline.

## The page

Host stat cards and the busiest containers sit above the fleet table.
Search by name, Compose project, or ID. The table loads one page at a time
and can group containers by Compose project. Expand **Host history** to
review the CPU, memory, and load charts.

Expand **Project coverage** for all local Compose projects and standalone
containers across every page. Select a project to filter the container list by
exact name. The summary stays fleet-wide while you search. Sample counts cover
running containers with CPU and memory measured within 90 seconds of the
displayed check. Older readings are stale. Containers without a usable reading,
stopped containers and absent expected containers appear separately. A stale
or incomplete inventory shows the last known counts.

Management is separate from sampling. Viewing a project does not enable log
collection, alerts or deployment access. Remote machine reports and host
services are outside the local Docker inventory.

Open a container for its image, normalized security posture, baseline,
and current findings. Live metrics are shown for containers with a sample.

## Security activation and findings

Schema migration leaves container security disabled so backup and rollback
rehearsals remain inert. The native service activates monitoring as
`system:startup` after migrations succeed. Activation does not approve,
ignore, restart, or modify anything. Admins review unknown containers in the
complete inventory while posture, process, and writable-layer collectors
create durable finding episodes for:

- risky configuration such as privileged mode, host namespaces, Docker
  socket access, root, mutable filesystems, excess capabilities, missing
  resource limits, exposed ports, and baseline drift;
- kernel-like process names, executables in temp or user-local paths,
  suspicious privilege transitions, and sustained PID spikes;
- added executables and modifications to runtime-sensitive paths; and
- a critical correlation when the same newly added executable is running.

Evidence is bounded metadata only. Environment values, raw command
arguments, arbitrary labels, host mount sources, file contents, client
addresses, and credentials are not stored. Admins can acknowledge, manually
resolve, or suppress a finding; later detection can open a new episode.
Viewers remain read-only.

Collector failures are findings too. **Partial coverage** means existing
findings remain active because absence was not proven. **Stale** means the
source has not succeeded within its freshness window. The Performance
collector cards show last success, safe error category, effective interval,
and dropped records.

## API

- `GET /api/system/containers` — paged current inventory and freshness.
- `GET /api/system/containers/{id}` — lifecycle and safe posture detail.
- `GET /api/system/history?metric=all&hours=N` — host history,
  bucketed to at most 1500 points (default 24h, max 168h).
- `GET /api/security/summary` and `/api/security/findings` — posture and
  bounded finding episodes.
- `GET/POST/PATCH/DELETE /api/security/policies...` — audited global or
  service policy management; mutations are admin-only.
- `GET /api/onboarding/suggest?container=<name>&probe=false` and `POST /api/services` —
  promotion draft and creation.

Shapes and bounds are in the [REST API reference](./api/index.html){target="_self"}.

## Limits and operating boundary

- Reconciliation is polling plus best-effort event wakeups. A container that
  is created and removed entirely between both can be missed; Docker event
  history is bounded, not a forensic audit log.
- `docker top` and `docker diff` are snapshots. Namespace/rootkit evasion and
  in-memory-only behavior can be invisible. Findings indicate evidence, not
  proof of compromise or attribution.
- The Docker socket is root-equivalent even when mounted `:ro`; restrict host
  and Touch Grass access accordingly.
- Touch Grass has **no automatic containment**. It never kills a process,
  stops a container, edits an image, blocks traffic, or rotates credentials.
  Operators investigate and contain through their existing incident runbook.
- Raw observations default to 168 hours, lifecycle events to 720 hours, and
  resolved finding episodes to 2160 hours. Unresolved findings are preserved
  until an operator or complete recovery resolves them, subject to the total
  SQLite budget.

## Virtual machines

Set `TOUCHGRASS_MACHINES_FILE` to an absolute path to an operator-owned JSON array and set `TOUCHGRASS_REPORT_DIR` to a directory containing recent reports. Restart Touchgrass when changing the inventory. Without an inventory Fleet keeps its existing local view.

```json
[{"name":"worker-east","role":"Job processing","service_id":"jobs","console":"https://console.example.org/hosts/worker-east"}]
```

A trusted adapter should atomically replace `worker-east.json` every 30 seconds. Limit each reporter to its own file and keep the inventory outside the report directory. Each JSON report supplies an RFC 3339 UTC time in `at`, a systemd service state in `state` and an optional `release`. Fleet marks reports older than 90 seconds stale. Missing or malformed reports yield unknown status. The service state does not establish VM power or application readiness.

The existing host.read permission protects the inventory. The optional service link opens the log search under the current user's permissions. The HTTPS console link leads to the provider's own sign-in. No cloud tokens or command execution are needed by the server.

## Optional host collection modes

Docker polling remains on by default. Set `TOUCHGRASS_DOCKER_POLLING=off` for a systemd-only collector and restart. The Fleet screen hides Docker inventory and daemon-only panels and keeps independent host samples and history. This option controls observation. Continue to restrict access to the Docker socket independently. When Docker polling is on, a failed daemon refresh retains the legacy combined freshness and separately exposes host freshness.

The machine adapter can include CPU, used memory and used disk as percentages from 0 to 100, uptime_secs, restarts and an optional HTTP probe result of ready or failed. Use cpu_percent, memory_percent and disk_percent. Legacy state-only reports remain valid. Missing readings stay blank.

### Multiple checks on one machine

Run `python3 scripts/fleet/host.py /etc/fleet/host.json` on the observed host. A minimal configuration follows.

```json
{
  "primary": "catalog",
  "checks": [
    {"name": "catalog", "kind": "http", "port": 8000, "path": "/ready"},
    {"name": "jobs", "kind": "systemd", "target": "jobs.service"},
    {"name": "cache", "kind": "redis", "host": "127.0.0.1"},
    {"name": "store", "kind": "postgres", "host": "127.0.0.1"},
    {"name": "proxy", "kind": "docker", "target": "edge-proxy"}
  ]
}
```

Use an operator-owned file. Set one primary and up to 32 uniquely named checks. Only the primary sets service state. HTTP accepts 2xx without following redirects. PostgreSQL uses pg_isready and Redis uses redis-cli PING. Those commands require local clients. TCP checks with host and port prove reachability only. Docker reads the named container health or running state through the reporter’s existing CLI context. Avoid granting a collector socket access. Use state targets for systemd and Docker. Use readiness targets only with a protocol probe. Independent failures remain visible alongside the primary state.

Schedule every 30 seconds. Send stdout through the existing trusted per-host transport and atomically rename a complete file to the configured machine name. Match upload limits to the number of checks. A report sends names, check kinds, outcomes and available host metrics. It omits endpoint addresses. Host history retains up to 30 distinct collector observations in memory. A collector restart clears it. The newest report may arrive before the history sample. Service environment edits for machine targets belong to the external operator.

## Kubernetes namespace preview

Set `TOUCHGRASS_CLUSTER_REPORT` to an operator-owned JSON file on the collector. A separate read-only adapter can run `scripts/fleet/report.py --context CONTEXT --cluster-id STABLE_ID --namespace NAMESPACE` every 30 seconds. Supply an explicit kubeconfig to that process with permission to list Deployments and HPAs in the selected namespace only. Atomically rename the output into place on success. Avoid partial files. Grant the collector read access only. The collector does not need kubectl, a cluster credential or a control endpoint.

The current preview supports one trusted namespace visible to host.read users. The default version 1 report contains names, workload UIDs, replica counts, timestamps and HPA recommendations including CPU utilization when available. Use `--pods` with namespace list access to ReplicaSets and pods to discover regular containers by controller UID. Add `--log-events` only with explicit get access to pods and pods/log. The adapter reads at most 12 running containers per report, up to 20 lines and 4096 bytes each. It forwards only timestamps and five fixed event categories (starting, ready, warning, error, fatal). Other messages are discarded. Deferred means the container was skipped. Unavailable means reading failed. No events does not guarantee an error-free service. Read full logs separately through your authorized operator console. Set `paused` to true with an empty deployments array to explicitly suspend observation during planned downtime. Reports over 256 KiB are rejected. After 90 seconds the view becomes stale. A missing report never means zero replicas. Unset the variable and restart to remove this panel. Kubernetes continues to manage scale independently.

### Several services on the same host

An inventory row may add a `services` object mapping service IDs to named checks, for example `{"catalog-ui":"site","catalog-jobs":"jobs"}`. Configure each observe-only service with its mapped target, such as `machine://east/checks/site`. A matching fresh check controls that service independently of the host’s primary service state. A mismatch, absent check or stale report gives unknown health. A systemd check indicates process state only. Fleet links each mapping to its own application logs. Existing service_id mappings keep their ready and state targets.

## Container diagnostics

Open **Fleet → Diagnostics** on a native Linux cgroup v2 installation. Set `TOUCHGRASS_DIAGNOSTICS=observe` and restart Touch Grass to begin one-minute sampling. The default is `off`. Local inventory must be enabled. No change to monitored applications is required. The sampler matches the standard Docker cgroupfs and systemd layouts and looks for Docker, containerd and Touch Grass under system.slice. Custom layouts, remote engines, missing permissions and private container namespaces may leave targets or counters unavailable. Avoid broadening host permissions to fill gaps.

Fleet readers can sort by share of total host CPU, anonymous memory, signed 30-minute growth and write rate. Rates require two readings. A dash means unknown. A new container generation starts a new baseline. Host daemon consumption is separate from application consumption. Disk rates describe kernel accounting, which can omit or delay buffered writes. They do not identify files or predict storage charges.

Open a target to review the last day. The server retains minute samples for up to a day and hourly aggregates for up to seven days, with earlier eviction at 131,072 buckets or 2,048 target generations. The logical budget is approximately 32 MiB. Physical SQLite, WAL and backup space can differ. Administrators can request a live one-second process ranking, limited to 128 processes and one drill-down every five seconds. Short-lived processes can be missed. Process memory can include shared pages.

### In-app alerts

Start in observe mode. Review debug-level dry-run findings over normal and peak traffic for 24–48 hours. Set `TOUCHGRASS_DIAGNOSTICS=alerts` to enable inbox notifications. These initial rules are fixed and separate from the service rule editor.

- CPU averages at least 25% of the entire host over five minutes.
- Anonymous memory lows rise across three ten-minute windows by at least 64 MiB and 20% overall, after a startup allowance. This is a possible retention signal. Use runtime-specific evidence to confirm a leak.
- The five-minute write rate averages at least 2 MiB/s and three times the prior hour's median, with at least three minutes at or above 2 MiB/s.

Findings require sufficient observations for the same generation. Repeat alerts have a 30-minute cooldown. Recovery needs two consecutive healthy evaluations. Missing readings cannot signal recovery. Managed notifications follow service scope. Host notifications are fleet-wide. Opening detailed diagnostics requires fleet access.

### Capture a CPU profile

An administrator must install the optional local profiler separately and set `TOUCHGRASS_PROFILER=on`. See the distribution's `deploy/profiler/README.md` for systemd units, permission checks and staging validation. Use a dedicated service account. Never grant the web server profiling capabilities. The helper samples one cgroup's user-space CPU at 49 Hz for 15 seconds. Capture is manual, with one active job and a five-minute server cooldown. Use **Cancel** to stop early.

Set `TOUCHGRASS_PROTECTED_ROUTE` to a canonical family such as `checkout` when using the configured Nginx timing source. With this setting, capture requires fresh coverage and matching non-preflight traffic in the previous five completed minutes. Errors, very slow responses, or a sustained latency breach block capture. The guard evaluates the timing data independently of the alert inbox. It cannot detect unobserved payment problems. Host pressure, a stale inventory, recent lifecycle events and managed deployment activity also block capture. External deployment visibility depends on event collection.

Read the flame graph from callers to callees. Width represents sampled CPU share, not elapsed request time. Zoom or search to inspect a branch. The ranked table separates self from inclusive samples. Missing symbols and stripped binaries reduce precision. JavaScript frames may remain unresolved. A profile cannot reconstruct past stacks or time spent waiting for I/O. Compare its window with route latency and dependency metrics in Performance.

Frames stay in memory for up to an hour, limited to five profiles across the host. Restarting Touch Grass clears them. To stop, cancel active captures, turn profiling off, disable the helper socket and restart Touch Grass. Set diagnostics to off to stop trends and notifications as well. Existing database history remains subject to trimming when sampling resumes.
