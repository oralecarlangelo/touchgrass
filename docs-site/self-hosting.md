# Self-hosting

One static binary, one SQLite file, no dependencies. Everything below
runs anywhere Linux runs; the [troubleshooting](/troubleshooting) page
covers the common mistakes.

## Run it

```bash
export TOUCHGRASS_DB=/data/touchgrass.db # default ./touchgrass.db
./touchgrass serve                       # listens on 127.0.0.1:8080
cat /data/initial-admin-password         # first boot only: the one-time admin password
```

## First login

There is no default password. On the first boot touchgrass generates a
one-time password for the `admin` account and writes it to
`initial-admin-password` in the same directory as the database, readable
only by the user the server runs as. The server logs where the file is,
never what it contains.

1. Read the file (`docker compose exec touchgrass cat
   /data/initial-admin-password` in the Docker image).
2. Sign in as `admin` with it. The console shows one screen: choose your
   own password (12 characters or more).
3. That is it — the one-time password stops working and the file is
   deleted. Create a second admin in **Users** so one lost password never
   locks everyone out.

Everyone can change their own password later from the account menu;
doing so signs them out everywhere else.

**Adding people.** Create accounts in **Users**. A `viewer` is
read-only; a `developer` can also deploy and manage alerts. You can
limit either to selected services, so someone sees, and deploys, only
what they work on. The password you set is temporary: the
user replaces it at first login. See [Users, roles & access](/access).

**Lost a password** and no other admin can reset it in **Users**? On the
host, as the user the server runs as and with the same `TOUCHGRASS_DB`:

```bash
touchgrass users reset-password                  # the admin account
touchgrass users reset-password --username dana  # anyone else
```

It prints a new one-time password once; the account must replace it at
the next login. The reset is recorded in the audit trail. The command
changes the database only: sessions that account already holds on the
running server become limited to the change-password screen on their
next request. An admin's reset in **Users** ends them outright.

**Prefer to set the password yourself?** Export
`TOUCHGRASS_ADMIN_PASSWORD` (12 characters or more) before the first
boot: the admin is seeded with it and no change is forced. It is ignored
once an admin has chosen a password.

`migrate up` runs automatically on boot; the binary self-applies
schema versions. Put it behind nginx or Caddy for TLS, set
`TOUCHGRASS_COOKIE_SECURE=true` behind HTTPS, and rate-limit
`/api/auth/login` — the reference nginx config does all three.

## Your first service

A new install manages nothing: the inventory starts empty. Open **Fleet**,
which lists every container on the Docker daemon, and promote the ones
you want to a managed service; touchgrass drafts the definition for you
to review. `POST /api/services` does the same from a script.

**Upgrading from v0.4.0 or earlier?** Those versions inserted three
services from the project's first deployment (`tn-api`, `tn-fe`,
`admin-fe`) into every new database. Upgrading never removes services,
so if your inventory lists those three and they are not yours, delete
them from each service's page.

## Configuration

| Variable                           | Default            | Meaning                                              |
| ---------------------------------- | ------------------ | ---------------------------------------------------- |
| `TOUCHGRASS_ADMIN_PASSWORD`        | (empty)            | Optional seed for `admin`; empty = [generated one-time password](#first-login) |
| `TOUCHGRASS_DB`                    | `./touchgrass.db`  | SQLite path (WAL sidecars live alongside it)         |
| `TOUCHGRASS_ADDR`                  | `127.0.0.1:8080`   | Listen address; keep loopback behind a proxy         |
| `APP_ENV`                          | `prod`             | `dev` enables the Vite proxy; `prod` serves embedded |
| `TOUCHGRASS_COOKIE_SECURE`         | `false`            | Set `true` behind TLS                                |
| `TOUCHGRASS_ENV_KEY_FILE`          | (empty)            | 0600 key file enabling [env management](/env)        |
| `TOUCHGRASS_ENV_KEY`               | (empty)            | Inline hex key — development only                    |
| `TOUCHGRASS_METRICS_INTERVAL`      | `30s`              | Container sample cadence                             |
| `TOUCHGRASS_WATCH_INTERVAL`        | `5s`               | Live-color poll cadence                              |
| `TOUCHGRASS_LOG_POLL_INTERVAL`     | `5s`               | Container log tail cadence                           |
| `TOUCHGRASS_CUTOVER_TIMEOUT`       | `10m`              | Deploy script ceiling                                |
| `TOUCHGRASS_RETENTION_METRICS`     | `168h`             | Metric sample age trim                               |
| `TOUCHGRASS_RETENTION_NOTIFICATIONS` | `720h`           | Notification age trim                                |
| `TOUCHGRASS_RETENTION_DEPLOYS`     | `8760h`            | Deploy + probe-sample age trim                       |
| `TOUCHGRASS_RETENTION_ERRORS`      | `720h`             | Occurrence age trim (issues follow)                  |
| `TOUCHGRASS_INGEST_MAX_OCCURRENCES` | `10000`           | Occurrence count cap per service                     |
| `TOUCHGRASS_RETENTION_LOGS`        | `168h`             | Log line age trim                                    |
| `TOUCHGRASS_LOGS_MAX_LINES`        | `50000`            | Log line count cap per service                       |
| `TOUCHGRASS_RETENTION_SDK_LOGS`    | `7`                | SDK (application) log age trim, in whole days        |
| `TOUCHGRASS_POSTGRES_CONTAINER`    | (empty)            | Postgres container for health + jobs; empty disables |
| `TOUCHGRASS_POSTGRES_USER`         | `postgres`         | Local-trust postgres role for health and jobs        |
| `TOUCHGRASS_POSTGRES_DB`           | `postgres`         | Database health checks and backups target            |
| `TOUCHGRASS_DB_BACKUP_DIR`         | `./backups`        | pg_dump artifacts plus `.sha256` sidecars            |
| `TOUCHGRASS_DB_BACKUP_KEEP`        | `14`               | Newest backups retained after each backup            |
| `TOUCHGRASS_DB_BACKUP_INTERVAL`    | `24h`              | Scheduled-backup cadence; `0` disables               |
| `TOUCHGRASS_REDIS_CONTAINER`       | (empty)            | Redis container for the health chip; empty hides it  |
| `TOUCHGRASS_SCRIPTS_DIR`           | `scripts`          | Deploy helper scripts; relative resolves at app root |

Durations parse Go syntax (`30s`, `10m`, `168h`).
`TOUCHGRASS_RETENTION_SDK_LOGS` is the exception: a whole-day count.

## Data and backups

State is `touchgrass.db` plus `-wal`/`-shm` sidecars — back them up
together, ideally with SQLite's backup API against a quiet moment.
The DB holds prod log lines and error payloads: `chmod 600`, keep it
off shared backups, and treat read access as production access.

## Sizing

The steady-state footprint is small: sampling every 30s, log polls
every 5s with a 2k-line cap, retention sweeping on schedule. The two
knobs that move disk are `TOUCHGRASS_LOGS_MAX_LINES` and
`TOUCHGRASS_INGEST_MAX_OCCURRENCES` — size them from a day of real
volume, then leave them alone.

## Health and performance on separate hosts

The service picker, Fleet and Performance use different evidence. Check each after installation.

1. The service picker uses each service's health target. For an HTTP service, use a GET endpoint returning 200 from the collector's own network context. A shell on the same host can have different access. A timeout warrants checking service-level network restrictions. A WebSocket or systemd URI will fail an HTTP check.
2. For observe-only recreate services, map the service ID in the [fixed machine inventory](/fleet). Set `health_url` to `machine://east/ready` for the machine named east. The local reporter must supply an active state and a successful `probe` value of `ready`. Use a real protocol check at the workload, for example a WebSocket opening handshake. Report `failed` on failure. For a process without a listener, `machine://east/state` checks only active state. It cannot prove progress through a queue. Keep deployment scripts disabled for these identities. Deployment and blue-green checks still require HTTP.
3. Missing, mismatched and stale reports yield unknown. A failed check or inactive process yields unhealthy. Check the evidence and report time under the service overview and compare with Fleet. A fresh host heartbeat or successful SDK log proves neither readiness nor queue progress.
4. On a collector without Docker access set `TOUCHGRASS_DOCKER_POLLING=off`. This disables local container polling, Docker log volume, Docker events and associated container scans. Past records remain available. It does not disable an explicitly configured database container command. Leave container settings empty on a host without Docker access.

### Choose database sources independently

For Performance, set the owning `TOUCHGRASS_PERFORMANCE_SERVICE_ID` to one registered service. This setting alone cannot collect data. Select at most one mode per engine. The existing Docker mode uses the exact container name on the collector's Docker engine. For standalone databases or containers on another host, use reachable private addresses. Install psql or redis-cli in the collector runtime as appropriate. No remote Docker daemon is required.

Example with a separate PostgreSQL container and standalone Redis on a private network.

```sh
TOUCHGRASS_PERFORMANCE_SERVICE_ID=orders
TOUCHGRASS_POSTGRES_CONTAINER=orders-db
TOUCHGRASS_POSTGRES_USER=observer
TOUCHGRASS_POSTGRES_DB=orders
TOUCHGRASS_REDIS_ADDRESS=cache.internal:6380
TOUCHGRASS_REDIS_TLS=on
```

For direct PostgreSQL replace the container line with `TOUCHGRASS_POSTGRES_ADDRESS=db.internal:5432`. For Docker Redis remove both Redis lines and set `TOUCHGRASS_REDIS_CONTAINER=orders-cache`. A conflicting pair, invalid address or missing owning service fails startup. For IPv6 use bracketed addresses. Direct mode only collects performance metrics. It grants no backup or restore operations.

Use a dedicated monitoring role, private transport and verified certificates. Supply client authentication outside the UI, for example a private libpq passfile with PGSSLMODE=verify-full and a protected runtime secret for REDISCLI_AUTH. Never put passwords in addresses or commands. Check connectivity from the service sandbox before enabling a source. Nginx can run independently with an approved timing log mounted read-only at TOUCHGRASS_NGINX_TIMING_LOG. Never substitute a raw access log.

After restarting the collector reload the browser. Inspect authenticated GET /api/services and /api/collectors/status across two refreshes. Confirm advancing timestamps, source ownership and expected disabled sources. If switching endpoints, verify new samples before retiring old access. Remove the new address and restore the previous source to roll back. Before downgrading to a build without machine targets, restore compatible health URLs.

### Collect performance data for multiple projects

Keep existing primary settings to preserve their checkpoints. The following optional comma-separated lists add independent read-only sources. They also work without a primary service. The example covers several registered service IDs.

```sh
TOUCHGRASS_HTTP_LOG_SERVICES=orders-api,billing-api
TOUCHGRASS_NGINX_TIMING_LOGS=orders-web=/logs/orders.jsonl,billing-web=/logs/billing.jsonl
TOUCHGRASS_POSTGRES_SOURCES=orders-api=pg/monitor/orders,billing-api=pg/monitor/billing
TOUCHGRASS_REDIS_SOURCES=orders-api=orders-cache
```

- Choose one HTTP source per service. The Docker log reader uses existing Touch Grass log rows. It recognizes JSON records with an allowed `req.method`, numeric `res.statusCode` and numeric `responseTime` in milliseconds. It assigns the fixed route family `other`. HTTP timing storage excludes paths, headers and bodies. It starts with the newest 1,000 lines and follows up to 1,000 more per cycle. Missing timings and malformed lines do not enter the aggregate. Only use a stream that emits one completion record per request. Counts cover observed completions.
- For Nginx, mount a distinct approved timing file per service read-only. Keep each stream isolated at the producer and rotate by rename and reopen. Never reuse a file across services.
- PostgreSQL entries use `container/user/database`. Use a dedicated monitoring role. The additional probes isolate activity and statement counters to each database, omit cluster-wide WAL and background writer data and leave database administration and backup targets unchanged. The configured maximum connections value is server-wide.
- Redis entries use `service=container`. Assign shared Redis to one owner. Its statistics cover the whole Redis instance and cannot identify which project caused activity.
- Register services before enabling collection. The four lists accept up to 32 sources in total. Invalid entries, attempts to configure two sources of the same kind for one owner, and repeated target paths or database/container pairs fail startup. The existing primary settings continue to support direct database addresses.

Restart Touch Grass. Check `/api/collectors/status` for `http_log:orders-api`, `nginx:orders-web`, `postgres:orders-api` or `redis:orders-api`. Each cursor tracks success separately from the latest observed record. A quiet poll can succeed with no new observations. Verify counts against the matching service before relying on alerts. Polls run serially to limit load. If collection falls behind, check the reported sampling times and database overhead. To roll back, remove the relevant list entries and restart Touch Grass. Prior aggregates remain available until retention expires.

### Verify the runtime shown in the console

- For multiple containers on one host, leave Docker polling enabled. Compare the container count with the local inventory, check the inventory timestamp and switch between individual containers, average and maximum in service Performance. The maximum is calculated independently for CPU and memory at each sample time. An unreachable enabled daemon should still show a collection problem.
- For machine reports, Dashboard counts active reports and labels the collector filesystem. Check each report in Fleet. A missing report leaves power state unknown. Services with machine health targets show Observe only. Touch Grass refuses deploy and rollback for them and retains history.
- With Docker polling off, Databases still shows the local store and configured targets. Storage retains host capacity and separately authorized object storage. Image changes and prune are disabled. Security keeps earlier episodes and separates collector incidents from workload findings. Disabled container scans provide no VM coverage.
- Follow Service logs from Fleet and check Application for the last 24 hours. Container services default to Containers for the last hour. Explicit link bounds take priority. Both sources remain selectable. Activity shows up to 50 rows per source for the last day. The same message sent through two sources can appear twice.
- Check that HTTP timing data belongs to the selected service and time window. Missing samples show as unavailable. A disabled collector can still have historical data. Check the collector timestamp before using a historical average as a live signal.

### Runtime coverage

For a service deployed by an independent blue/green rollout, use
`TOUCHGRASS_OBSERVE_PAIRS=orders=shop/api` to observe both `api-blue` and
`api-green` in Compose project `shop`. The registered recreate target must be
one of those two names. Only use this for two instances of the same service
under one access scope. Leave out any pair managed by two service owners.
This setting changes monitoring only. Deployment commands retain the saved target.

Set `TOUCHGRASS_DIAGNOSTICS=observe` first. Verify that Fleet has recent
resource samples. Switch to `alerts` to record sustained CPU, memory, disk
write and collection gaps in the local inbox. An active local service with
no fresh container readings or successful Docker log polls for more than
three intervals (at least two minutes) triggers a notice after a further
minute of missing evidence. Recovery clears the notice state.
The independent process profiler can stay off.

Open a service's **Performance → Workload** to scan up to 4,096 recent log
lines or 8 MiB. The panel requires log read access. It recognizes numeric
JSON fields `workerCpuMs`, `elapsedMs`, `rssMiB`, `timerLagMs` on parent reports
and `childCpuMs`, `wallMs`, `childPeakRssMiB` on individual completed jobs.
Emit `queueWaitMs` when a job starts. Use interval CPU deltas and avoid duplicate
reports. Overlapping span CPU is excluded. HTTP evidence includes combined
access logs, timed JSON response records and slow-request summaries. Coverage
depends on which events a service emits. The panel never returns log text.
