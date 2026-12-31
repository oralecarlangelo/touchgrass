# Host security-event ingestion

Touchgrass can turn a dedicated privacy-safe JSONL stream from an edge or host
control into durable security findings. This source is optional and isolated
from request serving: an unavailable or malformed stream cannot stop the
monitored service.

## Event contract

Each newline-terminated record must contain only bounded labels:

```json
{"timestamp":"2026-11-02T05:04:53Z","event_type":"security_probe","rule_id":"edge.malformed_server_action","category":"traffic","severity":"medium","confidence":"high","source":"nginx","action":"blocked","method":"POST","status":"404"}
```

Do not include raw paths, query strings, client addresses, headers, cookies,
referrers, or user agents. Touchgrass ignores unknown JSON fields and never
copies them into evidence, but the producer should omit them so the source file
itself remains privacy-safe.

Valid categories are `posture`, `process`, `drift`, and `traffic`. Severities
are `low`, `medium`, `high`, or `critical`; confidence is `low`, `medium`, or
`high`. Identifier fields use lowercase letters, digits, dots, underscores, and
hyphens and are limited to 128 bytes.

## Enable and verify

Set both the absolute source path and the existing owner service:

```bash
TOUCHGRASS_SECURITY_EVENT_LOG=/var/log/nginx/security/events.jsonl
TOUCHGRASS_SECURITY_EVENT_SERVICE_ID=web
TOUCHGRASS_SECURITY_EVENT_INTERVAL=5s
```

The file must be read-only to the Touchgrass process and writable only by its
producer. Restart Touchgrass, generate one controlled blocked request, and
verify one `traffic` finding with the producer rule ID and `blocked` action.
Then confirm an ordinary request and a valid application action create no
finding. Rotation by rename/create is supported; a changed inode or truncated
file increments the source's dropped-record counter.

To roll back, unset both source variables and restart Touchgrass. Existing
findings remain available for their normal retention period.

## Review findings against inventory

Under **Container security**, select **Review high and critical matches** to
clear the search and focus on open or acknowledged high and critical findings
whose exact container ID was running at the displayed inventory time. Check
that timestamp and collector coverage before acting. This snapshot can age
between scans. If inventory is incomplete, running matches are unknown and an
empty priority list cannot establish recovery.

Use **All workloads** to return to the full history. **No running match**
includes stopped, replaced and absent containers. Compare the original ID,
last observation and deployment history before resolving an episode.
**Host event** identifies an external security stream. Collector incidents
remain on their own tab. Changing filters never acknowledges, suppresses or
resolves an episode.

The detail view shows whether Touch Grass recorded an in-app alert when the
episode opened. A recorded alert does not confirm external delivery or human
review. If recording failed, verify the notification service and check the
findings list directly. No record can also mean the severity was outside the
configured alert policy.

## Optional aggregate host check

Set `TOUCHGRASS_HOST_CHECK_FILE` to an absolute local JSON path and restart
the console. The trusted producer should atomically replace a regular file in
a protected directory, owned by root and readable by the console group (0640).
Use a static human label and fixed lower-case counter names. Never include
identifiers, free text, account information or individual records.

```json
{"label":"Queue review","checked_at":"2026-12-31T00:00:00Z","state":"review","counts":{"retry_limit":2,"pending_review":1}}
```

The fleet security summary reads up to 4 KiB on demand. Each of at most 16
counters is an unsigned 32-bit integer. The producer supplies `ok`, `review`
or `error` with an RFC 3339 timestamp. A successful check can have empty
counts. Errors, missing or invalid reports and snapshots aged 35 minutes
or more hide counts. Use Refresh to load a new snapshot. No background
request or notification is generated. Remove the setting and restart to
disable the panel.
