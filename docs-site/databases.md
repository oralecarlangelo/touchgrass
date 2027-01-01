# Databases

The **Databases** page reads a shared heartbeat for Docker databases and
Touch Grass's own SQLite database. PostgreSQL backups and restores use
the container configured as the backup target.

## Health at a glance

- **Docker databases** appear automatically from inventory on EC2 and other
  hosts where Touch Grass can read the local Docker daemon. Recognized
  images include PostgreSQL, Redis, Valkey, MySQL, MariaDB, and MongoDB.
- **Freshness** shows when inventory was observed. A running container can
  confirm database readiness when it supplies a healthy Docker health check.
- **PostgreSQL and Redis** show configured targets and their observed
  container status. Database metrics from configured collectors are on
  the **Performance** page.
- **SQLite** shows the local file size and recent availability. Integrity
  checks run as part of separate maintenance operations.

**Refresh heartbeat** reads the latest snapshot. The shared collector picks up
Docker startup and lifecycle changes on its own schedule. If inventory is stale
or unavailable, open **Fleet** to check the Docker collector and socket access.
Expand **Backups and job history** to load the backup files and recent jobs.

## Backups

The Backup button streams `pg_dump -Fc` to
`TOUCHGRASS_DB_BACKUP_DIR/<db>-<UTC>.dump` (mode 0600) with a
`.sha256` sidecar, then trims to the `TOUCHGRASS_DB_BACKUP_KEEP`
newest (default 14). One job at a time — a second trigger gets 409
`busy` while one runs.

Backups also run on a schedule: every `TOUCHGRASS_DB_BACKUP_INTERVAL`
(default `24h`, `0` disables), starting one interval after boot. A
scheduled tick never overlaps a running job — it logs and skips — and
scheduled runs audit under the `scheduler` actor so they read apart
from console-triggered ones in the audit log.

Manual dumps dropped in the same directory list and verify like
any other backup — but they count toward the keep trim, so move
anything the trim must never eat. Dumps compress well (gigabytes
in, hundreds of megabytes out), so watch volume headroom, not the
job: each backup is another few hundred megabytes until the trim.

Every backup can be re-verified from the list (checksum, then
`pg_restore --list` over the dump), and every backup writes a
`db_backup` audit entry.

## Release recovery checklist

Use this checklist in each project's deployment runbook. Touch Grass manages
logical dumps and reports host activity. The project's backup tools and
release scripts must implement physical backups, write-ahead log (WAL)
archiving and the release checks below.

### Choose the release path

| Question | If yes | If no or unknown |
| --- | --- | --- |
| Are the active and candidate schema, migration files, tool versions and configuration identical, with every migration accounted for in the live ledger? | Check for other writes | Take a fresh backup |
| Is the release free of backfills, startup data changes, financial repairs and destructive scripts? | Check recovery | Take a fresh backup |
| Are the scheduled dump, isolated restore test and physical base current, with an unbroken WAL archive for this cluster and timeline? | Create a named restore point | Take a fresh backup |
| Did the segment containing the point finish archiving and pass verification? | Record the release ID, point, WAL position and base ID, then skip the extra dump | Take a fresh backup |

For a fresh backup, check available space, write to a temporary file, verify
the archive listing and checksum, then publish it. Stop before writes if
verification fails. For a risky change, rehearse the recovery procedure and
confirm that the backup covers all affected databases and dependencies.

### Set a policy for each project

Record the owner, maximum acceptable data loss, recovery time, timezone and
where the copies live. Local copies share the host's failure risk. Losing
the disk can destroy production and every local recovery point together.

An example for a PostgreSQL service with frequent releases follows. Adjust
the numbers to measured write volume, available space and recovery targets.

| Protection | Example schedule | What to retain |
| --- | --- | --- |
| Logical dump | Daily at 03:00 local time | Seven daily, four Sunday and three first-of-month copies, reusing overlaps |
| Physical base | Wednesday and Sunday at 05:10 | Two generations that passed isolated recovery |
| WAL | Stream continuously and monitor lag and gaps | All segments needed from the oldest retained base through the latest point |
| Change backup | Before migrations or manual data changes | Five routine release copies. Protect incident and manual copies separately |
| Restore test | Weekly for logical dumps and after every physical backup | Record verification time, recovery duration and results |

A logical dump cannot serve as the base for WAL replay. Verify the physical
backup manifest, cluster identity and timeline. Test replay **past the end
of the base backup** to a known target. Check the exact replay position and
a known transaction. A missing segment invalidates recovery across the gap.
Keep the last working chain and establish a new verified base before resuming
skips. Expire WAL only after accounting for every retained recovery target.

Use one scheduler per backup set. If an external scheduler takes over, first
verify its backup and restore, then disable the duplicate interval. Keep
protected files outside directories subject to count-based trimming. Stagger
jobs, prevent overlap, cap client CPU and transfer rate, and measure the
database process separately. Reserve space for a new backup, an expanded
restore and normal database growth. Alert on missed jobs, old restore tests,
archive lag, low space and unexpected fallback dumps.

### Rehearse and measure

1. Restore to an isolated database with empty storage, no production mounts
   and no outbound connections. The console's **Restore** action targets
   the configured live database. Keep it out of this drill. Check table
   counts, indexes, migrations and application invariants.
2. Test a missing WAL segment, stale receipt and low disk space on disposable
   fixtures. Confirm fallback to a verified dump or a stop before changes.
3. Deploy a compatible test image, switch back to the previous image and
   check health and persisted writes. An application rollback leaves the
   database in place. If the old app cannot read the new schema, stop and
   use the reviewed database recovery plan.
4. Compare a baseline and candidate under similar traffic and cache conditions.
   In **Fleet** record host and container CPU before, during and after release.
   In **Performance** check database load when configured. Align samples with
   the release log for pull, recovery check or dump, migration, cutover and
   health checks. Record mean and peak CPU, sampling interval, total duration,
   free disk and request failures. Mark gaps in coverage. Shorter releases
   can still have high peaks.

## Restores

The Restore button takes a backup filename (typed to confirm) and
runs, in order:

1. **Safety backup** `<db>-pre-restore-<UTC>.dump`. If this fails,
   the restore aborts before touching anything.
2. **Drain** every other backend on the database. The app starts
   erroring here — expected, not a failure signal.
3. **`pg_restore --clean --if-exists`** into the live database.
   The database itself is never dropped — only its contents are
   replaced. Names must already exist in the backup dir.
4. **Verify**: `SELECT 1` plus a public-schema table count,
   recorded in the job detail.

Plan restores off-peak: the app errors from step 2 until step 4
completes (minutes at scale). Every restore writes a `db_restore`
audit entry. Rehearse in isolation first. After an authorized live restore, check
application health and login, then keep the safety backup until sign-off.

## Jobs

Backup and restore run as jobs with streamed progress and a
durable detail row. A restart orphans a running job's row; boot
reconciles it to failed ("interrupted by restart") rather than
leaving it hanging.

## API

- `GET /api/databases` — health cards.
- `GET /api/databases/backups` — backup list with age and size.
- `POST /api/databases/backups` — start a backup (409 `busy` when
  one runs).
- `POST /api/databases/backups/{name}/verify` — re-verify a backup.
- `POST /api/databases/restore` — restore `{"name": "<file>.dump"}`.
- `GET /api/databases/jobs`, `GET /api/databases/jobs/{id}` —
  job list and detail.

Shapes are in the [REST API reference](./api/index.html){target="_self"}.

## Limits

- Managed PostgreSQL and Redis targets are configured by container name
  (`TOUCHGRASS_POSTGRES_CONTAINER`, `TOUCHGRASS_REDIS_CONTAINER`)
  — one of each per host. Discovery can show multiple containers.
- Scheduled backups run on a fixed interval from boot, not a
  wall-clock time: the nightly run drifts with restarts. For an
  exact 02:00 window, disable the scheduler (`0`) and call the
  API from cron instead.
- No point-in-time recovery: restores replace contents from a
  full dump. Keep the safety backups until each restore is
  signed off.
