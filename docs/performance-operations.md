# Performance operations

Touch Grass correlates bounded native infrastructure signals without an APM
agent, OpenTelemetry, application request bodies, or raw SQL. Correlation is an
investigation aid, not a distributed trace and not proof that one signal caused
another.

## Safety contract

- Touch Grass receives read-only Docker, host-filesystem, Nginx-log,
  PostgreSQL-statistics, and Redis-statistics access.
- The Nginx stream contains an approved route family, never a raw URI, query,
  client address, header, cookie, referrer, or user agent.
- PostgreSQL collection uses numeric statistics only. Redis collection uses
  `INFO`, bounded command-family totals, and no keys or values.
- Minute and hourly aggregates are retention-bound. SQLite maintenance uses
  bounded delete batches, passive WAL checkpoints, a byte budget, and online
  snapshots. Automatic snapshots keep the newest
  `TOUCHGRASS_SQLITE_BACKUP_KEEP` files (default 14).
- Historical data remains readable when one collector is stale. A missing
  source never becomes a numeric zero.

Run `./scripts/performance-soak.sh` after a build to repeat the privacy,
overhead, SQLite-growth, and API-latency smoke check.

## Prepare Nginx

1. Copy `deploy/nginx/route-families.map` and
   `deploy/nginx/timing-log.conf` into Nginx's `http` context.
2. Create `/var/log/nginx/ticketnation-performance` for the Nginx worker. Do
   not grant Touch Grass write access.
3. Review every route-map change with the API owner and privacy reviewer.
   New families must also be added to the parser allowlist; unknown paths stay
   `other`.
4. Run `nginx -t`, reload Nginx, and confirm JSON lines are produced. A timing
   log failure must not stop request serving; alert on Nginx write errors.
5. Rotate the dedicated file by rename/create and signal Nginx to reopen logs.
   Do not use copy-truncate unless testing its dropped-record warning.

The Compose deployment mounts the output directory read-only at
`/var/log/nginx/ticketnation-performance`. Set:

```bash
TOUCHGRASS_PERFORMANCE_SERVICE_ID=tn-api
TOUCHGRASS_NGINX_TIMING_DIR=/var/log/nginx/ticketnation-performance
TOUCHGRASS_NGINX_TIMING_LOG=/var/log/nginx/ticketnation-performance/requests.jsonl
```

The service ID must already exist in Touch Grass. A missing service fails
startup rather than attributing data to the wrong workload.

## Multi-service ownership

Use the [multi-project source settings](../docs-site/self-hosting.md#collect-performance-data-for-multiple-projects) for additional independent streams. Keep the primary Nginx file in place when adding another service. Each additional service requires its own dedicated timing stream or structured Docker HTTP records. A shared Redis target has a single owner. Verify scoped collector status and the last recorded timestamp before investigating a missing service signal.

## Roll out one source at a time

Take a SQLite snapshot and capture baseline Touch Grass CPU, memory, and DB
size first. Use at least one representative traffic window per step.

1. **Nginx:** set the timing path and service ID; keep PostgreSQL and Redis
   container variables empty. Verify request count, route families, latency,
   rotation recovery, and zero privacy matches.
2. **PostgreSQL:** set `TOUCHGRASS_POSTGRES_CONTAINER`, user, and database.
   The commands run through the already-mounted Docker socket using local
   read-only statistics queries. Verify connections, transactions, resets,
   and collector freshness before continuing.
3. **Redis:** set `TOUCHGRASS_REDIS_CONTAINER`. Verify memory, clients,
   hits/misses, evictions, command-family totals, and freshness.
4. **Existing Docker/log signals:** verify container CPU/memory, lifecycle
   events, and log-volume buckets align with the same service. These reuse the
   existing Touch Grass Docker and log collectors.

Source switches are independent and require no schema rollback:

| Source | Enable | Disable / rollback |
| --- | --- | --- |
| Nginx timing | absolute `TOUCHGRASS_NGINX_TIMING_LOG` | unset only that path |
| PostgreSQL | set `TOUCHGRASS_POSTGRES_CONTAINER` | unset the container (also hides PostgreSQL health/backups) |
| Redis | set `TOUCHGRASS_REDIS_CONTAINER` | unset the container (also hides Redis health) |

Restart Touch Grass after changing source configuration. Old aggregates remain
until retention expires. Never delete migrations to roll back a collector.

## Collector stale, error, and loss response

1. Open **Performance → Collector status**. Record the source, last success,
   last recorded sample, safe error code, and dropped-record count.
2. Confirm the source independently:
   - Nginx: file exists in the Touch Grass container, is readable, grows, and
     its inode/size match the host.
   - PostgreSQL: container exists; the configured local-trust role can query
     `pg_stat_database` and connection limits.
   - Redis: container exists and `redis-cli INFO` succeeds.
   - Docker/log sources: socket is readable and the target container still
     exists under the expected Compose labels.
3. Fix only the failed source. Do not clear its cursor. A rename rotation is
   detected by file identity; truncation resets the offset and increments the
   loss counter.
4. Confirm a new success timestamp. Historical panels should have remained
   available throughout the outage.

If parse drops increase, stop the Nginx source first, preserve several rejected
lines outside SQLite, and compare fields to `timing-log.conf`. Never paste raw
production paths or headers into an issue.

## PostgreSQL resets and `pg_stat_statements`

PostgreSQL restart, failover, `pg_stat_reset`, or counter wrap invalidates the
previous baseline. Touch Grass marks that bucket as a reset and does not emit a
negative rate. Start comparisons after the reset marker.

Statement-level metrics are optional and need a maintenance window:

1. Record a pre-change parameter snapshot and verify extension compatibility.
2. Add `pg_stat_statements` to `shared_preload_libraries` using the platform's
   managed configuration, restart PostgreSQL, and run
   `CREATE EXTENSION IF NOT EXISTS pg_stat_statements` in the target database.
3. Confirm application health and numeric statement rows. Touch Grass calls
   `pg_stat_statements(false)` to omit SQL text, filters to the configured
   database and sums visible counters across roles for each query ID. The
   top 50 by cumulative execution time supply numeric deltas. On a shared
   cluster, earlier samples can include other databases. Compare fresh
   buckets after deployment and monitor other databases separately.
4. Roll back by disabling statement collection first. To remove the server
   preload, schedule another restart, restore the prior parameter value, and
   optionally drop the extension only after retention/ownership review.

## Redis pressure

- Rising memory near `maxmemory` plus evictions indicates capacity or policy
  pressure; inspect the approved Redis admin tooling, not keys in Touch Grass.
- Blocked clients or persistence errors are operational incidents even when
  HTTP latency has not risen yet.
- A hit-ratio shift is a correlation. Validate application behavior and deploy
  timing before assigning cause.

## SQLite disk pressure and recovery

Touch Grass warns when the configured `TOUCHGRASS_SQLITE_MAX_BYTES` budget is
exceeded. Check the DB, `-wal`, snapshot directory, and host filesystem—not
only the DB main file. Do not delete a live WAL.

For recovery:

1. Stop Touch Grass cleanly and preserve the DB, `-wal`, and `-shm` together.
2. Copy the newest file from `TOUCHGRASS_SQLITE_BACKUP_DIR` to a new path; keep
   the damaged files untouched for diagnosis.
3. Run `sqlite3 <copy> 'PRAGMA integrity_check;'`; require `ok`.
4. Start Touch Grass against the verified copy, let migrations run, and check
   collector status plus bounded Performance reads.
5. If no snapshot is usable, copy all three live files together and use
   SQLite's documented recovery tooling offline. Never run destructive repair
   against the only copy.

Passive checkpoints can report busy readers; the next maintenance pass retries.
Investigate repeated busy state or sustained WAL growth before forcing a
checkpoint.

In the Compose deployment, snapshots live under `/data/backups/sqlite` on the
persistent `touchgrass-data` volume. Retention removes only regular files that
match Touch Grass's timestamped `touchgrass-*.db` snapshot name; unrelated
files are left untouched.

## Investigation workflow

1. Choose the smallest useful range and service.
2. Compare p95/p99 and error rate with container, PostgreSQL, Redis, log, deploy,
   restart, OOM, and health-transition signals.
3. Use range-preserving links to logs, issues, deploy history, or database
   health. Treat “correlates with” as a lead, not a conclusion.
4. Record the hypothesis, confirming evidence, counter-evidence, and a measured
   remediation. Application fixes belong in their own change and rollback.

## Full rollback

1. Unset `TOUCHGRASS_NGINX_TIMING_LOG`,
   `TOUCHGRASS_POSTGRES_CONTAINER`, and `TOUCHGRASS_REDIS_CONTAINER`; restart
   Touch Grass and verify its health endpoint.
2. Remove the read-only Nginx and host mounts after the stopped container no
   longer needs them.
3. Remove the Nginx timing `access_log` directive and route map, run
   `nginx -t`, then reload. Keep normal application access logging unchanged.
4. Leave schema and historical aggregates intact for retention. Restore the
   prior Touch Grass image/config if the UI or API itself must roll back.
5. Compare CPU, memory, disk, and request latency to the captured baseline and
   document the rollback result.

## Finding costly HTTP routes

Open Performance → HTTP routes for the selected service and time window.
Total time ranks summed request durations. Concurrent calls overlap, so this
is neither elapsed page time nor CPU usage. Switch to P95 latency for slow
responses or Server errors for 5xx counts. Compare with the previous window
and check the request count before interpreting a change. The chart shows
six leading groups above zero. The table includes up to 100 groups returned
by the API, ordered by P95 before truncation. Each group covers every sample
in the window, however long it is.

Percentiles are the upper bound of a timing bucket (10, 25, 50, 100, 250 or
500 ms, then 1, 2.5 or 5 s), so read a P95 of 500 ms as "95% took 500 ms or
less". Anything past the last bound shows as `> 5 s`. In the API the value
stays 5000 and `p95_above_5s` is true.

Open a row for:

- **Server time** and **First byte**: average upstream response and header
  time. Requests the proxy answered itself are left out. An average response
  well above server time usually points to the connection, not the app.
- **Average size** and the number of requests **over 5 s**.
- **Served by**: the same route split by upstream. Use it to find one slow
  instance, or to compare the two sides of a rollout.

**Compared with** uses the period just before by default. To check a release,
pick an earlier start; the comparison has the same length and must end before
the selected window starts. Ranges longer than 25 hours read hourly rollups,
which count whole hours. Shorter ranges read minute buckets, so a comparison
older than the minute retention (seven days by default) finds no samples.

For additional deployment-specific groups, set TOUCHGRASS_ROUTE_LABELS to a
comma-separated list of up to 128 reviewed labels such as catalog_search,basket.
Each must begin with a lowercase letter and use at most 40 lowercase letters,
digits or underscores. Map only fixed labels at the proxy. Never derive them
from a user, URL segment, tenant or query. Unknown labels still become other,
including a label that differs only in case. Restart the collector before
enabling the matching proxy labels: samples read earlier stay in other for
good. Old samples remain in their original groups and stay readable after
their label is removed from the list.

## Browser measurements

Performance → Page loads reads a separate series for first load (PAGE),
navigation (NAV), or in-page activity (LOAD). Each view reads only while open,
with the same service and time permissions as HTTP routes. Use the section
filter, compare total duration with P95 and sample size, then cross-check the
HTTP routes panel for the same window. These are independent aggregates.
They cannot prove causation or reconstruct a particular session.

Open a row to see **Waited on**, the same screen split by the `upstream_addr`
value of the sample. A producer can set it to a fixed label for the request
that held the page up. Use letters, digits and `._:-[]` only, at most 64
characters. Values with a space, comma or semicolon are stored as `multiple`;
any other character, such as a slash, as `other`.

Producers can emit the existing timing format with a fixed browser_kind
(PAGE, NAV or LOAD), allowlisted route_family, request_time in seconds,
status "204", bytes_sent and request_length "0", and connection_requests "1".
Do not trust public headers as HTTP measurements. At the producer, validate
labels and durations, rate-limit submissions and omit identifying fields.
These are untrusted estimates. The normal HTTP method alone cannot create
a browser observation. Rollups keep the browser kind separate and exclude
these records from HTTP alerts, summaries and timelines. Use the browser_kind
parameter on the authorized performance/routes read to select one stage.
