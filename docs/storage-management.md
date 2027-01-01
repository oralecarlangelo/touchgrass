# Storage management

Operations → Storage (`#/images`, preserving existing links) combines host filesystem capacity, Docker storage accounting, the image inventory and an optional S3-compatible bucket manager. The dashboard disk label opens this view.

## Capacity and deploys

The free-space chart uses the latest host reading in each UTC hour for up to seven days. The growth estimate needs at least three readings spanning 24 hours. Time to the limit assumes the same average daily growth continues. It disappears when space stops declining, data becomes stale or free space falls below the limit. The host sampler works even when Docker polling is disabled.

| Status | Trigger |
| --- | --- |
| Low headroom | Free space below the larger of 22 GiB and 12%, or projected to reach the floor within 72 hours |
| Below limit | Free space below the larger of 15 GiB and 10% |
| Unknown | Missing or stale host data |

The first warning and escalation to blocked generate in-app notifications. Recovery resets the alert. The dashboard reports readiness even with enforcement off. A warning alone allows deployment.

Set `TOUCHGRASS_DEPLOY_GUARD=true` and restart to enforce admission for new Touchgrass cutovers and recreate runs. The controller rechecks disk space at launch and rejects a request with HTTP 409 if the host is below the limit, CPU is at least 95%, memory has less than 10% free, required readings are unavailable, or a run is already in progress. Emergency rollbacks can run unless the same service is busy. The lock covers one controller. Keep separate checks for external runners, other controllers and any build paths on different filesystems. Set the flag back to false and restart to return to advisory mode.

## SQLite snapshots

If a backup takes longer than two maintenance intervals, health checks look for recent writes to the scheduled file. A stalled or failed copy still reports a failure. A progressing backup has at most 45 minutes from the last successful sweep. When a snapshot overruns its interval, the scheduler runs one catch-up sweep immediately.

The dashboard shows local raw and archived counts, bytes and the newest snapshot timestamp. Filesystem paths and hashes stay on the host. The inventory refreshes on startup and maintenance passes. It excludes unfinished raw snapshots, including files with open SQLite journals. Archive counts alone do not establish recoverability.

- **Default** — classic retention trims older raw copies to `TOUCHGRASS_SQLITE_BACKUP_KEEP` (14 by default). Existing archives remain untouched.
- **Opt in** — stop any independent compressor after its current job finishes. Check the snapshot directory, ownership and available space, then set `TOUCHGRASS_SQLITE_BACKUP_COMPRESS=true` and restart. Only one scheduler should manage compression. Leave this flag off while an external timer is active.
- **Verify** — each maintenance pass handles at most one eligible closed copy aged at least 48 hours, always preserving the newest three raw copies. A successful round trip must match the original SHA-256 before the raw file is removed. Inspect the resulting `.db.zst` and `.db.sha256` pair. The retention threshold now flags excess archives for review. Archives accumulate until an operator acts.
- **Restore drill** — copy both files into an empty, private scratch directory. Run `zstd -d <snapshot>.db.zst` and `sha256sum -c <snapshot>.db.sha256` there, then run `sqlite3 -readonly <snapshot>.db 'PRAGMA integrity_check;'`. Expect `ok`. Never decompress over a running database.
- **Roll back** — check the raw retention count first, disable compression and restart. Resume an external timer only after the in-process job has stopped.

## Disk accounting and cleanup

`GET /api/storage/usage` requires `host.read` and fleet scope. It reads a cached background snapshot. The collector waits at least five minutes between scans. Images, build cache and containers each have a 50-second deadline. The volume scan runs last and has up to four minutes. Scans never overlap. After a volume timeout, the running collector waits at least 30 minutes before retrying volumes. Other measurements continue on schedule. During that wait the report still lists `volumes` as missing and shows the timeout.

On a cold start, the dashboard can show writable layers and independent cleanup estimates while volumes are still being measured. A fresh report with only `volumes` in `missing` excludes volumes from the project breakdown. An empty error category means the scan is in progress. A timeout leaves these partial figures available. Stale data or any other missing measurement hides the cleanup preview. Refresh the report after the scan completes to see combined sizes.

The `applications` chart groups measured container writable layers and volumes by the Compose project label. Unlabeled objects remain in the inventory. Bind mounts, logs, backups and filesystem metadata are outside Docker accounting. `unknown_sizes` marks incomplete byte counts. `image_layers_bytes` counts shared layers once. Never sum image sizes, cache estimates and host usage. Docker and the host can use different filesystems.

The read-only `cleanup` preview counts untagged images without a digest reference, child image or container and estimates their private bytes when Docker supplies shared sizes. It excludes images carrying `touchgrass.keep=true`. Cache review covers idle, unshared records at least 24 hours old without recent use. The default host cache budget of 10 GiB is advisory. Set `TOUCHGRASS_BUILD_CACHE_BUDGET_BYTES` to change it. No cache, volume or bucket data is deleted.

An administrator can separately confirm a Docker dangling-image prune. Touchgrass checks a fresh inventory before pruning. An untagged image with a digest reference or `touchgrass.keep=true` blocks the operation. Tag the protected image before retrying. The daemon receives both dangling-only and keep-label exclusion filters. Avoid concurrent image changes during cleanup because Docker cannot atomically combine the reference check and prune. Review actual reclaimed bytes in the audit record. The preview is an estimate.

## Connect MinIO or another S3-compatible store

An administrator can connect MinIO or another S3-compatible service directly from Operations → Storage. The form suggests MinIO's S3 API port (`9000`), verifies the credentials, discovers visible buckets, and requires an explicit allowlist selection before saving. Scoped credentials without account-wide bucket enumeration can instead supply an explicit allowlist, which the server verifies one bucket at a time. Credentials are submitted only to the authenticated `host.manage` route, are cleared from the form after save/cancel, and are never returned by the API or written to audit details. The endpoint only needs to be reachable by Touch Grass: authenticated uploads and downloads stream through bounded same-origin routes, so a private loopback MinIO endpoint works without exposing credentials or changing bucket ACLs.

The saved connection is an atomic mode-`0600` JSON file beside the SQLite database by default. This deliberately preserves compatibility with the existing operator-managed secret-file format and avoids putting retrievable credentials in SQLite. Set `TOUCHGRASS_OBJECT_STORAGE_FILE` to choose another path; an explicitly configured missing or invalid file still fails startup clearly. Operators using credentials that cannot enumerate account buckets can continue to provision this file manually with a narrow bucket allowlist:

```json
{
  "endpoint": "https://objects.example.com",
  "region": "us-east-1",
  "access_key": "REPLACE_WITH_SCOPED_ACCESS_KEY",
  "secret_key": "REPLACE_WITH_SCOPED_SECRET_KEY",
  "buckets": ["example-assets", "example-backups"],
  "writable": false
}
```

Use the S3 API origin, not the MinIO console URL. It must be reachable from Touch Grass; use HTTPS when it crosses a network. Keep credentials scoped to the listed buckets. Read-only access needs ListBucket and GetObject; opt-in writes additionally need PutObject and DeleteObject. No account-wide bucket enumeration, CORS, policy editing or root credentials are required. `buckets` is an operator allowlist, not an assertion that each bucket exists; setup checks access through S3.

All bucket routes require `host.manage` and fleet scope, including setup, browsing and download. Viewer/developer accounts cannot inspect bucket contents. Setting `writable: true` enables object mutations for admins. Connections saved from the UI become active immediately; externally edited files are loaded at startup.

## Bucket actions

- `GET /api/storage/buckets`: `{configured, writable, buckets}`; no secrets.
- `POST /api/storage/connection/discover`: validates a bounded connection request and returns visible bucket names; upstream failures return a generic response without credential or provider details.
- `POST /api/storage/connection`: re-verifies discovery, rejects unknown or duplicate selections, atomically saves the connection and activates it without a restart.
- `GET /api/storage/objects?bucket=…&prefix=…&after=…`: one ListObjectsV2 page of at most 100 objects/common prefixes, with an opaque `next` continuation token. The request has a five-second deadline and a 1 MiB response bound. Search is by key prefix, not substring. Page bytes and counts are clearly labelled; no full-bucket size scan runs during browsing.
- `POST /api/storage/action`: JSON `{action, bucket, key, filename?, confirmation?}`. The body is limited to 16 KiB; every action validates the bucket allowlist.
- `GET /api/storage/content`: streams one allowlisted object as an authenticated attachment with a two-minute deadline and bounded two-transfer admission. Object content is never rendered inline.
- `PUT /api/storage/content`: streams 1–104857600 bytes to an allowlisted writable bucket without buffering the object in memory. The generated UUID key avoids overwriting existing assets, and requested/completed/failed phases are audited. Existing application URLs do not automatically change to reference the new object.
- `folder`: creates a zero-byte key ending in `/`, with an If-None-Match precondition. S3 folders are prefixes, not filesystem directories.
- `delete`: requires `confirmation` equal to the full nonempty `key`, enforced by the backend. Deletes one current key only; never recursively deletes a prefix, removes a bucket, purges historical versions or bypasses object lock. Versioned deletion may add a delete marker rather than free disk space. The UI offers deletion for files only.

An audit intent must persist before issuing a grant or executing a mutation. Completion or grant issuance is then recorded, including the generated upload key. A result-audit failure is logged; the persisted intent remains available for investigation. Signed URLs and credentials are excluded from audit details.

## Verification and deployment

Entry points: `ImagesScreen`, `StoragePanel`, `BucketManager`; API client: `web/src/lib/api.ts`; route policy: `internal/http/routes.go`; storage adapters: `internal/docker/storage.go` and `internal/objectstore/`; audit migration: `0026_storage_audit.sql`.

Tests cover unknown sizes, shared cache accounting, persistent-volume labels, bucket allowlists, read-only writes, bounded listings, pagination, unique upload grants and request cancellation. Route policy matrices and OpenAPI cover all new endpoints. Migration tests preserve existing audit records.

Before enabling writes on a real store, exercise list/pagination, upload/download, folder creation and deletion against a disposable bucket, verify CORS, and check audit receipts. Production data has not been modified by preparing this change. Live host diagnosis, full directory scans, bucket-wide size/count inventories, retention-policy management, bulk operations and version-aware recovery remain outside this initial implementation.
