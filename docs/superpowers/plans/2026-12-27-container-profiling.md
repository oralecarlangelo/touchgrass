# Container diagnostics and CPU flame graphs

Draft scope and delivery plan • 27 December 2026 • Based on Touch Grass v0.10.27

## Decision

Ship lightweight resource trends separately from an optional on-demand CPU profiler. Keep both independent of application requests. Preserve the single-binary default install. A Linux host with no profiler should still show resource trends where permissions permit. Target local Linux hosts with cgroup v2 first. No new metrics server, per-container sidecars or external notifications. No production changes are part of this plan.

The first production question is which container or host daemon consumed resources during a slowdown. The second is which running code consumed CPU. CPU samples cannot reconstruct yesterday's stacks, prove a leak, or locate time spent waiting on a database. Keep the existing route, database, Redis and deployment evidence visible alongside profiles. Record an addendum to [ADR 0011](../../adr/0011-agentless-performance-diagnostics.md) before storing sanitized function names separately from numeric performance buckets.

## Operator flow

1. In Fleet, sort by CPU, anonymous memory growth, and storage writes per second. Include a separate host group for Docker, containerd and Touch Grass when readable. Show unknown coverage and last sample time. Never charge daemon work to a nearby container on timing alone.
2. Open a container's Diagnostics tab from Fleet or an inbox alert. Pin the incident window and container generation. Show trends and a ranked process table with CPU, resident memory, write deltas and data quality. Use the Performance timeline for context. Show when a process has exited or the container has been replaced.
3. Select a live authorized target and choose **Capture CPU for 15 seconds**. Show permission and symbol readiness, estimated duration, progress and Cancel. Show **No profile recorded** for an earlier incident. Never silently profile a replacement process.
4. Inspect an interactive flame graph. Width means share of sampled CPU stacks, vertical position means stack depth, and horizontal position does not represent time. Include search, keyboard zoom and reset, an accessible ranked table with self and inclusive samples, sample count and unresolved percentage. Distinguish native, runtime and application frames. A low sample count or poor symbol coverage gets a visible warning.
5. In-app alerts link to the relevant window and explain the values, baseline and gaps. No automatic production profiling, process kills, restarts, heap dumps, raw stack downloads or external paging in v1.

## What the signals mean

| Question | Evidence | Limitation |
|---|---|---|
| Which process is CPU-heavy? | Container cpu.stat deltas and bounded process CPU time deltas, expressed as a share of host capacity | Short-lived processes may exit between samples. Show unattributed CPU. |
| Is memory accumulating? | Track memory.current, anonymous memory, file cache, limits and OOM events separately. Rank processes by RSS trend. | RSS includes shared pages. A rising baseline suggests retention. Confirm leaks separately with runtime allocation or heap analysis. |
| Who is writing? | Sum per-device io.stat wbytes deltas for the target cgroup. Where allowed, rank processes using /proc PID write_bytes deltas. | Buffered writes, shared volumes, logging drivers and filesystem accounting can shift attribution. Counters do not identify a file, prove disk growth or measure EBS billing. |
| Why was a request slow? | Correlate request latency with CPU profiles, I/O pressure, dependency metrics and deployments. | CPU sampling misses blocked time. Off-CPU and per-file tracing need a separate design. |

## Delivery sequence

Estimates assume one engineer, existing CI, a representative Linux ARM64 staging host and an accessible Node fixture. Allow 11–17 engineering days plus a quiet observation period. Re-estimate if symbol support requires a runtime integration.

### 0. Establish feasibility and overhead • 1–2 days

- [ ] On staging, check cgroup v2 membership, readable controllers, process namespace mapping, PID access, perf permissions and available events. Test the default installation and an unprivileged deployment. Record availability per signal. Do not weaken host security settings.
- [ ] Run a native CPU fixture and a Node hot loop on ARM64. Compare default symbols with an explicitly opted-in test build using Node perf maps. Verify container path and PID namespace mapping. Test an unrelated busy container to prove isolation. Require the expected hot function to lead the eligible fixture and at least 80% named application samples for claiming full runtime support. Otherwise show partial support. No production Node flag changes.
- [ ] Compare host and Docker CPU, Touch Grass RSS, storage writes, dropped samples and checkout latency with features off, trends on, then a single capture. Repeat matched staging loads across at least 40 containers and two deployment cycles. Keep the no-profiler option if the capture gate fails.

### 1. Resource trends and process ranking • 3–4 days

- [ ] Add a read-only Linux adapter in internal/procstats with an unsupported fallback. Reuse existing inventory and cached cgroup mappings. Verify host, container ID, start time and PID start ticks before using deltas. Reject stale identities, nested double counting, counter resets and nonpositive time intervals. Never substitute zero for denied or missing reads.
- [ ] Add internal/service/resource_sampler.go independently of Docker request backoff. Start at 60 seconds for container counters. Collect process details for an active incident or an open Diagnostics view for at most two minutes, every five seconds, one target at a time, at most 128 processes per pass. Mark truncation. Retain only top contributors. No new Docker stats, exec, size or disk usage loops. Process history before a drill-down may be unavailable.
- [ ] Add a versioned migration and internal/store/resource_buckets.go for one-minute buckets keyed by host, target generation and minute. Retain 24 hours plus hourly rollups for seven days. Cap new trend storage at 32 MiB and measure actual SQLite page and WAL growth. Batch writes, evict oldest first and skip under pressure. Use bounded sanitized process labels without arguments.
- [ ] Register authorized history and live detail reads in internal/http/routes.go. Extend web/src/components/FleetScreen.tsx and ContainerDetail.tsx. Reuse performance/CorrelationTimeline.tsx where time and scope match. Test stale, partial, unauthorized, expired, unsupported, redeployed and idle states.

### 2. In-app findings • 2–3 days

- [ ] Add internal/service/resource_findings.go and reuse internal/store/notifications.go. Scope managed targets to service access, unmanaged targets and host daemons to host operators. Never attach an unrelated service to a host alert. Deduplicate per target generation and signal for 30 minutes. Show recovery after two healthy windows. Missing data means unknown.
- [ ] Replay proposed thresholds silently for 24–48 hours before enabling. Require at least 80% valid samples and no restart within the comparison. Tune per workload and suppress known maintenance only with recorded configuration. Keep existing checkout and host alerts unchanged.

| Proposed finding | Initial rule for replay |
|---|---|
| CPU hotspot | At least 25% of host CPU for five minutes on one target |
| Possible memory retention | Rising anonymous-memory low points across three successive 10-minute windows, growing by at least 64 MiB and 20% from the first to last window. Exclude startup and cache-only growth. |
| Sustained writes | Five-minute mean at least 2 MiB/s and three times the preceding hour's median. Require 45 valid baseline minutes. Display cumulative bytes. |

- [ ] Test growing, sawtooth, cache-only and flat memory fixtures, a bursty backup, a sustained writer, idle baseline, missing samples, restarts, cooldown and cross-service visibility. A finding never initiates a write to the monitored workload.

### 3. On-demand flame graphs • 4–6 days

- [ ] Add an optional local profiling helper isolated from the web process. Use Linux perf user-space sampling scoped to a verified target. Start at 49 Hz for 15 seconds, one capture per host, with five minutes between captures. No arbitrary command, path, PID, sampling parameter or remote endpoint from the client. Enforce the deadline in the helper even if the server disconnects. Disable unsupported modes.
- [ ] Authenticate the local caller and constrain capabilities to those verified in staging. Keep the main server unprivileged. Derive the target from trusted inventory and revalidate cgroup membership and process generation. Abort on target replacement, stale safety telemetry, deployment, unsafe load or cancellation. No kernel stacks, process arguments, environment, request data, source paths, memory dumps or raw addresses in persisted results. Aggregate in memory and discard raw samples.
- [ ] Add internal/service/profiles.go and internal/http/profiles.go. Register start, status, cancel and result routes with distinct capture and read permissions, CSRF safeguards for mutations, scope checks on every operation, audit events and strict quotas. Host daemon profiles require host privileges. Persist only bounded sanitized frame trees, timestamps and quality metadata. Limit to 2 MiB per result, five results per host and one hour of retention. Disable and purge independently.
- [ ] Add web/src/components/performance/FlameGraph.tsx and a ranked table. Escape labels, render no externally supplied HTML or SVG, and cap depth and frame count. Test recursive stacks, unknown frames, zero samples, malicious labels, keyboard navigation, cancellation, concurrent requests, permission revocation and cleanup after failure.

### 4. Verify and release • 1–2 days

- [ ] Run repository lint, race tests, integration tests, build and frontend tests. Exercise the production-like ARM64 setup with synthetic traffic. Compare at least three matched runs. Proposed gates are <1 percentage point additional mean host CPU for trends, <3 points during capture, <64 MiB added peak resident memory and <5% checkout p95 regression with no new checkout errors. Use at least 200 successful synthetic checkouts per comparison arm. An idle window cannot pass the latency gate.
- [ ] Start with one noncritical target. Pause capture on missing safety data, deployment, active checkout alert or sustained host pressure. On Ticketnation, use deployment configuration to select the protected signals. Require fresh short-interval pressure checks independent of the five-minute alerts. Keep automatic capture disabled. Expand only after reviewing overhead, disk usage, false positives and data coverage.
- [ ] Roll back by disabling captures, stopping the helper, then disabling the sampler and findings. Verify no orphan collectors or retained raw files, existing telemetry still works and overhead returns to baseline. No monitored application restart should be necessary.

## Design references

Use [Linux cgroup v2 accounting](https://docs.kernel.org/admin-guide/cgroup-v2.html) and [process I/O semantics](https://man7.org/linux/man-pages/man5/proc_pid_io.5.html) for resource attribution. Review [Linux perf access controls](https://docs.kernel.org/admin-guide/perf-security.html) and [Node.js flame graph support](https://nodejs.org/en/learn/diagnostics/flame-graphs) before a profiling trial. Revisit continuous eBPF profiling only if measured incidents routinely finish before an operator can capture them.
