# touchgrass Architecture

Companion to `BRD-touchgrass.md` (requirements) and
`PROJECT_STRUCTURE.md` (folder standard). Decisions below are binding;
change them via an ADR in `docs/adr/`, not by silent drift.

## System overview

One Go binary + one SQLite file. The binary serves the API, the embedded
UI and docs site, SSE streams, and the SDK ingestion endpoints;
background loops sample containers, probe health, collect logs, and
enforce retention.

```
                         ┌──────────────────────────────┐
                         │        touchgrass binary     │
                         │                              │
 browsers ──► :8080 ──►  │  internal/http               │
                         │   ├─ REST API (stdlib mux)   │
 managed apps            │   ├─ SPA (embedded web/dist) │
   │ SDK ──► :8080/ingest│   ├─ docs (embedded site)    │
                         │   ├─ SSE (/events)           │
                         │   └─ middleware (auth, log)  │
                         │                              │
                         │  internal/service            │
                         │   ├─ deploy/cutover (deploys)│
                         │   ├─ resources (metrics)     │
                         │   ├─ issues (error grouping) │
                         │   ├─ logs + sdk_logs (search)│
                         │   ├─ fleet/system (sampling) │
                         │   ├─ database (pg/redis)     │
                         │   ├─ performance (correlate) │
                         │   ├─ security (episodes)    │
                         │   ├─ onboarding (promote)    │
                         │   ├─ env (encrypted env file)│
                         │   ├─ notify (webhook/email)  │
                         │   └─ audit (append-only)     │
                         │                              │
                         │  internal/store (SQLite)     │
                         │  internal/secret (AES-GCM)   │
                         │  source adapters             │
                         │   ├─ nginxlog (HTTP timing)  │
                         │   ├─ dbstats (pg/redis)      │
                         │   └─ docker/probe            │
                         │  schedulers (sample, probe,  │
                         │   collect, roll up, retain)  │
                         └──────┬───────────────┬───────┘
                                │               │
                    Docker socket│               │SQLite file
                    (stats, ps)  │               │(volume-mounted)
                                ▼               ▼
                         containers      touchgrass.db
```

Outbound: the deploy engine shells out to service-configured cutover scripts
for cutovers and rollbacks; the env pillar writes each service's env file and
shells out to its configured validate and restart commands (ADR-0012). Repository examples may include a Ticketnation
blue-green adapter, but the engine has no Ticketnation-specific branch.
Notification providers POST webhooks or send email through generic contracts.

The optional console self-update boundary (ADR-0017) reads a published Touch
Grass release and starts only an exact version tag through a configured,
root-owned helper. A detached host job owns installation and durable status;
the HTTP process never replaces its own binary. This integration is disabled
unless the helper, status path, and public origin are configured.

## Project-agnostic boundary (decided)

Touch Grass core models deployments, services, signals, incidents, and
notification channels without knowing which application it monitors.
Ticketnation is the first production dogfood environment, not a product
dependency.

- Service identity, compose ownership, health URLs, cutover commands, source
  locations, and routing dimensions are data or configuration.
- Core packages must not branch on service IDs, customer names, domains,
  repository names, or specific email/cloud providers.
- Infrastructure integrations enter through narrow adapters. Standards-based
  contracts such as Docker, HTTP, SMTP, signed webhooks, PostgreSQL, Redis,
  and JSONL are preferred over project APIs.
- A provider-specific adapter may add capabilities but cannot become required
  for alert generation, storage, delivery routing, or dashboard rendering.
- Monitored services remain outside the Touch Grass trust and availability
  boundary. Failure or removal of a monitored project cannot prevent Touch
  Grass from starting or managing other services.
- Examples and fixtures may use Ticketnation names, but reusable behavior must
  also be covered by a generic fixture and must work unchanged when the service
  record is renamed.

Adding a project-specific exception to core behavior requires an ADR that
explains why configuration or an adapter is insufficient. Deployment overlays
and private runbooks do not require an ADR because they are not product logic.

## Layering and DI (decided)

- **Layers**: `http` (transport: parse, validate, respond) →
  `service` (domain logic, one service per pillar area) →
  `store` (SQLite persistence). `docker`/`probe`/`notify` are
  infrastructure helpers consumed by services, never by handlers directly.
- **DI**: manual constructor injection (`New(...)` in `cmd`), no framework.
  Matches the BRD's narrow-surface constraint; revisit only if wiring
  genuinely hurts (ADR required).
- **Don't**: no business logic in `cmd/` or handlers; no SQL outside
  `store/`; no cross-service imports (services share `model/`, not each
  other); no project/customer checks in core packages.
- Performance source adapters accept native Nginx, Docker, PostgreSQL,
  Redis, and log signals through narrow interfaces. They normalize data;
  services schedule collection and correlate aggregates; stores own cursors,
  buckets, rollups, and retention.

## HTTP design

- Stdlib `net/http` + Go 1.22 method+pattern ServeMux. No router framework
  in v1 (stdlib-first).
- Resources (authoritative list: `docs-site/openapi.yaml`, verified at
  100% route parity — re-check with every new route): `GET /api/health`
  (also the uptime probe
  target); services (CRUD incl. `DELETE`, metrics, deploys, deploy,
  cutover, rollback); onboarding suggest; alert rules; notifications;
  audit; users (admin-only account CRUD); per-service env (view, stage,
  reveal, diff, discard, import, apply, runs, revisions, rollback); issues (+ occurrences,
  rules, per-issue logs); container logs
  (+ stats, context); SDK logs ingest; API keys; fleet/system
  (containers, host history); databases (health, backups, restore,
  jobs); docker images (+ prune); `POST /api/ingest` (SDK error
  reports, per-project API key header); `POST /api/ingest/logs` (SDK
  structured-log batches, same key model); `GET /api/events` (SSE:
  metrics ticks, deploy progress, alerts); `/docs` (embedded docs
  site); global Performance summary/timeline/routes/PostgreSQL/Redis and
  collector-status reads; service-scoped Performance reads; `/*` (embedded
  SPA fallback). JSON everywhere, `[]` never `null`. Performance ranges,
  dimensions, sort fields, bucket counts, and page sizes are capped and
  validated at the HTTP/service boundary.
- Errors: internal chain with `%w`; boundary translates to
  `{error: <user-safe message>, code: <machine code>}` + status;
  technical detail goes to logs only.
- Middleware: multi-user auth (session cookie, admin/developer/viewer roles),
  structured request logging (method, path, status, duration).

### Monitoring reads

Monitoring pages consume the latest bounded heartbeat. Keep Docker calls,
service probes, and full database checks out of the page request path. Reuse
host inventory where it already exists, give observations a timestamp, and show
waiting, stale, and unavailable states separately. Keep refresh scoped to the
visible summary. Read backup artifacts and history on entry, explicit refresh,
and relevant job transitions.

Dashboard uses aggregate inventory counts and shares its notification read
with the header. Fleet reads its current inventory independently of history.
Expanding history reads all three bounded host series in one query. Opening a
service onboarding draft uses Compose metadata from the latest Fleet heartbeat.
An operator can check published health URLs from the draft before saving.
Use the registered route template in request timing logs to compare latency.
The log keeps the coarse family and omits raw identifiers and query values.

The Databases page reuses the local Docker inventory, collected at startup and
then on its existing schedule and lifecycle events. It recognizes common
PostgreSQL, Redis, Valkey, MySQL, MariaDB, and MongoDB images, and tracks
explicitly configured targets by container name or ID. This works on EC2 and
other hosts where Touch Grass can read the local Docker daemon. A running
container without a Docker health check has unknown database readiness.
Discovery neither reads credentials nor grants backup or restore access.
Managed databases and host processes outside Docker are not discovered.

The embedded SQLite heartbeat reads its version and file size every 30 seconds
with a deadline on the query. It does not scan SQLite for integrity.
Deep database diagnostics belong in a separate collector or an explicit
operation. A UI refresh only reads the latest observations.

## Data

SQLite file (`touchgrass.db`, volume-mounted). Schema areas:

| Area | Holds |
| ---- | ----- |
| services | name, compose project, strategy, health endpoint, ports |
| deploys | per-service cutover/rollback history: SHA, actor, timing, outcome, downtime secs |
| deploy_probes | per-run public-URL samples behind the downtime math |
| metrics | per-service container rollups (CPU/RAM/disk, restarts, uptime samples) |
| host/container_samples | fleet-wide samples for every container + host CPU/mem/load history |
| issues | fingerprinted error groups + occurrences (+ releases, issue rules) |
| log_lines | collected container log lines (short retention) |
| sdk_logs | SDK structured logs: level, severity, attrs, trace/span, release |
| performance buckets | one-minute HTTP, PostgreSQL, Redis, and log-volume aggregates plus bounded hourly rollups |
| collector_cursors | persisted source identity/offset, freshness, safe errors, and dropped-record counters |
| container_events | bounded Docker lifecycle, OOM, restart, and health-transition history |
| container_instances | all-state Docker identity, ownership, classification, safe posture, and presence history |
| security observations/findings | bounded scan metadata plus durable episodes, policies, baselines, and ignores |
| db_jobs | backup/restore job rows (dumps live on disk, not in SQLite) |
| audit | append-only action log (cutover, rollback, deploy, login, db_*, service_*, user_*) |
| users | managed login accounts: username, bcrypt hash, role, disabled flag |
| settings | alert rules, notifications, API keys, retention caps |
| env_entries / env_revisions / env_runs / env_validations | AES-256-GCM ciphertext per key (working set + applied snapshots), apply runs with step logs, last validator output; plaintext never stored |

- Migrations: versioned `migrations/*.sql` applied in order by an internal
  runner tracking `schema_migrations`. Forward-only in v1.
- Retention: max-age + max-bytes per area, enforced on a schedule by the
  binary itself. Minute Performance buckets default to seven days; hourly
  rollups and runtime events default to 30 days. Deletion is batched and the
  total SQLite budget plus per-class byte ceilings are enforced. Mandatory
  (BRD NFR-2), tested with a volume soak and online backup/recovery checks.

### Maintenance under load

The first sweep after migration 0035 counts existing log charges and container
events in a single read snapshot. Triggers maintain deltas during that read
and update totals in the same transaction as each subsequent change. The
baseline applies once, even after interruption. Log charges use the existing
SQLite text-length estimate. File size is reported separately.

Each scheduled sweep can process up to eight batches of 1,000 over-budget
logs and eight batches of 1,000 expired routine container exec events. Logs
and SDK logs share an oldest-first queue. Routine exec events expire after
24 hours. Other events keep their configured lifetime. Both performance
and security totals include shared events, but their contribution alone
cannot trigger eviction of unrelated records. Pressure remains visible
while age-based cleanup catches up. Audit records and unresolved findings
stay out of the deletion targets.

The journal reports sweep duration, class estimates and remaining pressure.
Health measures freshness from successful completion. A sweep that starts
on time has up to two maintenance intervals to finish. A late or failed
retry cannot clear a stale result simply by starting.

### SQLite write model

SQLite allows one writer at a time. `internal/store` makes that explicit
instead of letting connections discover it as `SQLITE_BUSY`:

- **One write connection, many read connections.** `store.Open` on a file
  opens a single write connection and a separate read-only pool
  (`query_only`). Store methods route by statement kind. Writers queue on the
  Go connection pool, so a waiting write is bounded by its caller's context
  and never fails with "database is locked" inside one process. In WAL mode
  the readers never block the writer and the writer never blocks them, so a
  slow scan cannot starve a page load.
- **Transactions begin `IMMEDIATE`.** A deferred transaction that reads and
  then writes is refused by SQLite without consulting `busy_timeout` when
  another writer got in between; taking the write lock at `BEGIN` removes
  that failure.
- **No long write transactions.** Retention and cap trims delete in chunks of
  at most 500 rows, each chunk its own transaction. The pool hands the write
  connection to a waiting writer between chunks, so an interactive write (an
  env edit, an audit row) waits for one chunk, not for a whole trim. A trim
  that is cancelled keeps its progress and resumes on the next pass.
  Maintenance and the per-service caps find the rows to delete on a read
  connection first; a target with nothing to trim never takes the write lock.
- **Collectors write a cycle at a time.** The sampler stores a cycle's
  container metrics and fleet samples in one transaction each instead of one
  write per container.
- **A second process waits.** CLI subcommands (`env import|set|apply`,
  `migrate`, `users reset-password`) open the same file while the server
  runs. Across processes SQLite's own lock applies: every connection sets
  `busy_timeout` to 30 seconds, and a command that still times out explains
  that another touchgrass process holds the write lock.
- **Pragmas.** `journal_mode=WAL`, `synchronous=NORMAL` (sync at checkpoints;
  a power loss can drop the last commits but cannot corrupt the file),
  `wal_autocheckpoint=1000` pages, `journal_size_limit=64 MiB` (the WAL file
  shrinks back after a checkpoint), `temp_store=MEMORY`, `foreign_keys=ON`.
- **Backups do not block writers.** `VACUUM INTO` runs on a connection of its
  own and only reads the live database. The WAL cannot be reset while a
  snapshot runs, so it grows for the length of the backup and shrinks after.

A `:memory:` database (tests) keeps a single shared-cache pool for reads and
writes; the model above applies to a database file.

## All-state inventory and container security

The authoritative inventory lists every Docker lifecycle state and stores
identity by container ID. Complete reconciliations infer absence; partial
reconciliations never do. Docker events reduce update latency but do not
replace polling. Live metrics remain a separate running-container stream, so
stopped rows correctly carry null metrics.

Security monitoring is native and read-only. Migrations leave activation off
so a migrated backup can be validated without collection; a successful
`touchgrass serve` startup activates posture, process, and writable-layer
collectors as `system:startup`. Each collector normalizes data before
the service layer: inspect excludes environment/arbitrary labels/host sources,
top keeps only executable identity, and diff keeps path operations without
contents. The security service fingerprints `(container, rule, baseline)` into
durable episodes, records bounded evidence, and emits notifications only on
open/recovery transitions. Partial coverage cannot resolve prior evidence.

Collectors expose last success, coverage, safe error category, effective
interval, and staleness through the shared collector-status projection. Raw
observations (168h) and container events (720h) trim before resolved findings
(2160h); unresolved findings remain durable within the global SQLite budget.
No detector path calls Docker mutation APIs or automatic containment.

Release gates are the generic compromise replay/privacy test, the 100-container
soak (`make test-security-soak`), full unit/race/integration/web validation,
and a pre-0019 online-backup migration rehearsal. Rollback restores the
untouched backup and previous binary; forward migrations are never reversed in
place.

## Agentless Performance diagnostics

ADR-0011 defines the boundary. A dedicated Nginx timing log, Docker stats and
events, read-only PostgreSQL statistics, read-only Redis statistics, and
existing log ingestion feed independent collectors. They store approved route
families and numeric aggregates only—never a raw URI, query string, SQL text,
Redis key, request payload, address, or user identifier. Unknown or sensitive
paths become `other`.

The Performance service selects bounded minute or hourly ranges and aligns
HTTP latency/error volume with resource, dependency, log, deployment, and
runtime markers. It describes evidence as correlation, not source-level
causality. A failed or stale collector reports its own status while historical
data and the other collectors remain available.

Summary and route reads total the whole range in SQL by method, route and
upstream. Every sample counts, and the number of rows returned depends on the
reviewed labels, not on the length of the range.

The web application exposes **Performance** under **Signals** and a
service-scoped **Performance** tab that reuses the same aggregate contracts.
Both views link to existing Logs, Issues, Deployments, Fleet, and Database
workflows for investigation.

## Auth (v1)

- UI/API: managed users with a role and a scope (ADR-0014). The
  role decides what a user may do: `admin` (full power), `developer`
  (read, plus deploy, alert management and env proposals; ADR-0015,
  ADR-0016) or `viewer`
  (read-only; every mutating route answers 403). The scope decides
  on which services: all of them, or a list in `user_services`.
  `internal/authz` holds the one role-to-capability table; every
  `/api/` route is a row of the route table in
  `internal/http/routes.go` naming its capability and how its
  service is found, and nothing under `/api/` is registered any
  other way. A service out of scope answers 403; a foreign or
  missing resource id answers 404; lists and the SSE stream carry
  only the caller's services; host-level routes need the
  all-services scope. Passwords are bcrypt-hashed
  in SQLite; sessions are server-side random tokens bound to a
  username, with role, scope and disabled state re-resolved per
  request.
  The bootstrap admin is seeded on first boot only: from
  `TOUCHGRASS_ADMIN_PASSWORD` when set, otherwise with a generated
  one-time password written to `initial-admin-password` beside the
  database, which must be replaced at first login (ADR-0013; while
  `must_change_password` is set the middleware allows only me,
  change-password and logout). Any user changes their own password
  at `POST /api/auth/password`. A
  last-enabled-admin guard rejects orphaning demotes, disables,
  and deletes. Binds localhost by default; public listen requires
  explicit config.
  Failed logins are limited by client IP. A loopback reverse proxy may
  pass that IP in `X-Real-IP`; the proxy must overwrite any caller-supplied
  value. Requests from non-loopback peers never trust the header.
- Ingestion: per-project API keys (`tg_<random>`), revocable, stored hashed.

## Config (12-factor)

Environment variables only in v1 (no config file, no Viper):

- `TOUCHGRASS_ADDR` (default `127.0.0.1:8080`), `TOUCHGRASS_DB`
  (default `./touchgrass.db`), `TOUCHGRASS_ADMIN_PASSWORD` (optional seed),
  `TOUCHGRASS_DATA_RETENTION_*` overrides, `TOUCHGRASS_ENV_KEY_FILE`
  (0600 key file; enables the env pillar) or `TOUCHGRASS_ENV_KEY` (dev).
- Logs to stdout, JSON via `slog`. Graceful shutdown on SIGTERM
  (drain HTTP + stop schedulers).
- Performance, maintenance, and each native source have independent enable
  conditions and bounded intervals. Empty source configuration disables only
  that collector; it never blocks application boot.

## CLI

Single binary, subcommands via stdlib `flag` (no Cobra in v1):

- `touchgrass serve` (default) — run the server
- `touchgrass migrate [up|status]` — one-off schema admin
- `touchgrass env import|set|apply --service <id>` — env pillar for installers
- `touchgrass version` — version + build SHA

## Web embedding and dev mode

- Prod: `web/dist` (Vite build output) and `docs-site/dist` (guides +
  API reference) embedded via `go:embed`; the Go binary serves both.
  Release flow builds the SPA and the docs site first (`make build`
  does all three), then Go.
- Dev: `make dev` runs API + `vite dev` side by side; the API proxies `/`
  to Vite when `APP_ENV=dev` so HMR works without rebuilds.

## SDK contract (`@touchgrass/node`)

- Captures uncaught exceptions + manual reports with stack traces,
  breadcrumbs, release/SHA tags; batches async over HTTPS+key.
- `logger` ships structured app logs (levels, attributes, release)
  to `POST /api/ingest/logs`, queryable beside container logs.
- OTel logs only (ADR-0009): auto-captured trace/span ids when
  `@opentelemetry/api` is present, OTel 1–24 severity end to end,
  plus an `@touchgrass/node/otel` exporter for OTel-native apps.
  No spans, no metrics, no APM.
- Zero dependencies (OTel API is an optional peer). Fail-open:
  guarded init, no sync IO, try/catch around everything; safe to
  leave enabled with ingestion down.
- PII scrub hooks run client-side before send.

## Distribution

- `touchgrass_<os>_<arch>` binaries via GoReleaser + a Docker image +
  `docker-compose.yml` (binary + volume for the SQLite file).
- Fresh-host install from README in < 30 min (BRD acceptance criterion).

## Errors and observability (internal)

- `slog` JSON everywhere; request middleware on all HTTP; `oops` for
  production errors needing traces/attributes; low-cardinality message
  templates with IDs as attributes (per `golang-error-handling`).
- Own `/api/health` doubles as the canary endpoint for external uptime
  checks.
- Collector status records last success, last safe error category, parse and
  persistence failures, and dropped records. These internal signals must not
  include rejected payload contents.

## Seams left for Phase 8

- `service`/`store` interfaces stay host-agnostic so multi-host agents can
  slot behind them; `docker/` is the seam an agent would remote.
- Tracing/APM stays out except OTel log correlation (ADR-0009);
  browser/mobile SDKs, custom roles, groups, SSO, and a general
  secrets manager are explicitly out — don't half-build them. The env
  pillar (ADR-0012) manages one env file per service and nothing more.
  Three fixed roles plus a per-user service scope (ADR-0010, ADR-0014,
  ADR-0015, ADR-0016) are the whole access model.
