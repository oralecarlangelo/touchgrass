# Users, roles & access
> **Last updated:** 2026-12-13 (optional MCP route and error categories). **Status:** Current.

Every account has a **role** and a **scope**. The role decides what the
user may do. The scope decides on which services.

| Role        | What it may do                                                    |
| ----------- | ----------------------------------------------------------------- |
| `admin`     | Everything: deploy, manage env and secrets, manage users. Always every service |
| `developer` | Read, plus operate: deploy, cut over, roll back, record a manual deploy, manage alert and issue rules, mark notifications read, propose non-secret env changes. On every service, or only on the services you select |
| `viewer`    | Read only. On every service, or only on the services you select   |

| Scope                 | What it covers                                                          |
| --------------------- | ----------------------------------------------------------------------- |
| **All services**      | Every service, services added later, and the host screens               |
| **Selected services** | Only the listed services. No host screens, and nothing of other services |

The host screens are Fleet, Security, Databases, Images, API keys, Updates,
fleet-wide Performance, and the audit rows that belong to no service
(logins, user management). They describe the whole machine, including
containers of other stacks, so they cannot be cut down to one service.
A user limited to selected services never sees them.

Accounts that existed before scopes were introduced keep their role and
have all services, so they work as they always did. No account becomes a
developer on its own: an admin has to give it that role.

## Give a developer limited access

1. Open **Users** and choose **New user**.
2. Enter a username and a **temporary password** (12 characters or more).
3. Choose the role: **viewer** to let them look, **developer** to let
   them also deploy the services you select.
4. Under **Services**, choose **Selected services** and tick the services
   they work on.
5. Create the user and pass them the temporary password directly.
   touchgrass sends no email.

At their first login they must choose their own password before they can
do anything else. After that they see their services and nothing more.

To change someone's access later, use **Access** on their row. The
change applies to their next request, and pages they have open follow
within a few seconds. Limiting a user who had every service asks you to
confirm, because it removes the host screens and every other service at
once.

## What a user limited to selected services sees

For each of their services: the service card and health, metrics and
performance, deploy history, logs and issues, alert and issue rules,
notifications, env key names with non-secret values, and the audit rows
of that service.

They do not see, and the API refuses:

- any other service, on any route, list, or live event stream;
- the host screens listed above;
- logins and user management in the audit trail;
- for a viewer, anything that changes state: deploys, env changes,
  rules, keys, users.

## What a developer can do

A developer reads everything a viewer reads. On the services in their
scope, and only there, they can also:

- **deploy, cut over and roll back**. This runs the deploy script an
  admin configured for that service, with nothing the developer can add
  to it: the only choice is the service and, for a cutover, the target
  colour;
- **record a manual deploy** in the history. The entry always carries
  their own username; an `actor` sent in the request is ignored;
- **create and delete alert rules and issue rules**;
- **mark notifications read**, one at a time or all at once. The read
  flag is shared, so a notification they mark read is read for everyone;
- **propose env changes**: add a new key, or change or remove a key that
  is not secret. The change is staged under their name and waits for an
  admin to apply it. See [Environment & secrets](env.md#proposals-from-developers).

Each of these writes an audit row under the developer's name against the
service it concerned, so anyone who can read that service can see who
deployed it, who changed its rules and who dismissed its alerts.

A developer cannot, on any service:

- apply, import, discard or reveal env entries, or roll an env revision
  back;
- stage, remove or re-flag a secret env key, or mark any key secret;
- replace or withdraw another user's pending env change;
- mint or revoke SDK keys;
- create, change or delete a service, its deploy script, its validate
  or restart command;
- manage users, databases, security findings, images or containers.

Give the role to people you would let run that service's deploy script
on the host. If someone should only look, leave them a viewer.

A user who has been granted no service yet sees a single message telling
them to ask an admin.

## Before you grant a service

- **Granting a service grants what its logs contain.** touchgrass does
  not redact log lines or error reports. If a service logs secrets or
  personal data, whoever can read that service can read them.
- **Check the secret flags first.** A user who can read a service sees
  the values of env entries that are not flagged secret. The env import
  guesses which keys are secret and can guess wrong. Open the service's
  Environment tab and review the flags before granting it.
- **New services are not granted automatically.** A user with selected
  services does not see a service you add later until you tick it. Only
  all-services users see new services at once.
- **Listing every service is not "all services".** It gives no host
  screens and does not include future services.
- **Deleting a service removes its grants.** A service created again
  under the same id starts with none.

## Passwords and sessions

- A new account, and an account whose password an admin reset in
  **Users**, holds a temporary password: it must be replaced at the next
  login. An admin's reset also ends that user's sessions at once.
- Everyone can change their own password from the account menu. That
  ends their other sessions.
- Disabling or deleting an account stops its next request.
- The last enabled admin cannot be demoted, limited, disabled or deleted.

## The access matrix

Each thing a user can do is a **capability**. `service` capabilities
need the service to be in the user's scope. `fleet` capabilities need
the all-services scope. `self` applies to the user's own account.

| Capability | Covers | Scope | viewer | developer | admin |
| --- | --- | --- | --- | --- | --- |
| `session.self` | Session, logout, live event stream, own password | self | yes | yes | yes |
| `service.read` | Service list entry, health, containers | service | yes | yes | yes |
| `metrics.read` | Service metrics and per-service performance | service | yes | yes | yes |
| `deploy.read` | Deploy history | service | yes | yes | yes |
| `deploy.trigger` | Deploy, cutover, rollback | service | no | yes | yes |
| `deploy.record` | Record a manual deploy | service | no | yes | yes |
| `logs.read` | Log search, stats, line context, issue logs | service | yes | yes | yes |
| `issues.read` | Issues, occurrences, issue detail | service | yes | yes | yes |
| `alerts.read` | Alert rules, issue rules, notifications | service | yes | yes | yes |
| `alerts.manage` | Create and delete alert and issue rules | service | no | yes | yes |
| `notifications.ack` | Mark notifications read | service | no | yes | yes |
| `env.read_keys` | Env key names, flags, non-secret values, diff, revisions, runs | service | yes | yes | yes |
| `env.stage` | Stage or remove an env entry. A developer proposes: new keys and non-secret keys only | service | no | yes | yes |
| `env.discard` | Drop all pending env changes | service | no | no | yes |
| `env.import` | Import the env file from the host | service | no | no | yes |
| `env.apply` | Apply env changes, roll back to a revision | service | no | no | yes |
| `env.reveal` | Decrypt one secret value | service | no | no | yes |
| `keys.read` | List SDK keys (prefix only) | service | yes | yes | yes |
| `keys.manage` | Mint and revoke SDK keys | service | no | no | yes |
| `audit.read` | Audit rows of a service | service | yes | yes | yes |
| `audit.read_all` | Audit rows of no service: logins, user management, host actions | fleet | yes | yes | yes |
| `host.read` | System, host history, container inventory, images, collector status, fleet-wide performance | fleet | yes | yes | yes |
| `host.manage` | Image prune, container approve and ignore | fleet | no | no | yes |
| `security.read` | Security summary, findings, policies | fleet | yes | yes | yes |
| `security.manage` | Finding workflow and policy changes | fleet | no | no | yes |
| `databases.read` | Database health, backup list, jobs | fleet | yes | yes | yes |
| `databases.backup` | Start and verify a backup | fleet | no | no | yes |
| `databases.restore` | Restore a backup | fleet | no | no | yes |
| `services.manage` | Create and delete a service, onboarding suggestion | fleet | no | no | yes |
| `developer.manage` | Developer grants and external change review | fleet | no | no | yes |
| `users.manage` | All user and access management | fleet | no | no | yes |
| `updates.manage` | Check and install a console release | fleet | no | no | yes |

Reading the table for a user limited to selected services: every `fleet`
row is "no", whatever the role. The API key screen is a host screen in
the console, although the API lets a scoped user list the key prefixes of
their own services.

A developer holds the viewer's rows plus `deploy.trigger`,
`deploy.record`, `alerts.manage`, `notifications.ack` and `env.stage`.
All five are `service` capabilities, so the role adds no host-level power even with
the all-services scope.

`env.stage` is part of the role too, and for a developer it is narrower
than the name suggests. The capability opens the two stage routes; past
them a user who does not also hold `env.apply` may only add new keys and
change or remove keys that are not secret. Everything touching a secret
answers 403 `env_secret_restricted`.

## How the API answers

The console hides what a user cannot use, but the API is what enforces
it. A raw HTTP client gains nothing.

| Request | Answer |
| --- | --- |
| The role lacks the capability | 403 `forbidden` |
| A service outside the scope, or one that does not exist (scoped user) | 403 `forbidden`, same body for both |
| A resource id (issue, log line, rule, notification) owned by a service outside the scope, or missing (scoped user) | 404 `not_found`, same body for both |
| `POST /api/notifications/read` without `service_id` (scoped developer) | Marks only the user's services |
| `POST /api/services/{id}/deploys` with an `actor` in the body (not an admin) | The `actor` is ignored; the entry carries the caller's username |
| `PUT` or `DELETE …/env/entries/{KEY}` on a secret key, or with `is_secret: true` (developer) | 403 `env_secret_restricted`, the same body whatever value was sent, and an `env.stage` failure audit row |
| `PUT` or `DELETE …/env/entries/{KEY}` on a key with another user's pending change (developer) | 409 `env_pending_by_other` |
| `GET …/env/diff`, `…/env/revisions` (not an admin) | The same lists without `rendered_sha256` |
| A host-level route, for a user limited to selected services | 403 `forbidden` |
| `GET /api/services`, `/api/notifications`, `/api/audit` | Only the rows of the user's services |
| Any route but session, password and logout, on a temporary password | 403 `password_change_required` |

`GET /api/auth/me` returns `all_services`, `services` and
`capabilities` for the signed-in user. In the [REST API](./api/index.html){target="_self"}
reference every operation states its capability and scope as
`x-touchgrass-capability` and `x-touchgrass-scope`.

Refused requests are written to the server log as `access denied` with
the user, capability, service and route. They are not audit rows.

## From the API

```bash
# Create a viewer limited to one service
curl -b cookies -X POST https://touchgrass.example.com/api/users \
  -H 'Content-Type: application/json' \
  -d '{"username":"dana","password":"a-temporary-pass","role":"viewer",
       "all_services":false,"services":["billing-worker"]}'

# Replace a user's role and scope in one step
curl -b cookies -X PUT https://touchgrass.example.com/api/users/7/access \
  -H 'Content-Type: application/json' \
  -d '{"role":"viewer","all_services":false,"services":["billing-worker","docs-site"]}'

# Create a developer who may deploy one service
curl -b cookies -X POST https://touchgrass.example.com/api/users \
  -H 'Content-Type: application/json' \
  -d '{"username":"sam","password":"a-temporary-pass","role":"developer",
       "all_services":false,"services":["billing-worker"]}'
```

An unknown role or service answers 400. Limiting an admin to a list, or
taking the admin role from the last enabled admin, answers 409.

## Developer grants and local MCP

Use **API keys → Developer access** for named developer credentials. SDK keys continue to send logs only. Grant management requires developer.manage. Operators must already have a private SSH path to the collector. Leave TOUCHGRASS_DEVELOPER_MANIFEST unset to disable the developer listener and grant management.

### Operator setup

Set TOUCHGRASS_DEVELOPER_MANIFEST to a root-managed JSON file readable by Touchgrass. The server opens a separate 127.0.0.1:8100 listener on startup. Keep it outside the console proxy. The service reads the file on each request. Replace the file atomically. Example for a disposable worker follows.

```json
{
  "billing-worker": {
    "Environment": "test",
    "Owner": "platform",
    "Revision": "r1",
    "ObservedAt": 0,
    "Events": ["request.done"],
    "Containers": false,
    "Entries": {
      "FEATURE_PREVIEW": {"Phase":"runtime","Classification":"internal","Present":null}
    }
  }
}
```

Publish only approved names and categories. Never include a value or raw environment dump. The owner updates ObservedAt in Unix seconds from a real observation and Revision when configuration changes. A missing, future or older-than-five-minute observation cannot establish presence. Build entries must be explicitly public. Runtime entries may be public, internal or secret. Omit Entries for log-only services. Containers enables stdout and stderr counts and timestamps. A combined log and diagnostics grant also enables numeric workload aggregates. The deployment owner remains responsible for the actual configuration, including on managed installations.

Select one service, then **New grant**. Enter a purpose and existing username, choose explicit services in that environment, permissions and lifetime (default seven days, maximum 30). The user and issuer must remain authorized. Granting proposals requires environment metadata and staging rights. Save the displayed credential once. Rotate to invalidate it immediately without extending expiry. Revoke to terminate access. History shows the last 100 actions from a 30-day window.

### Named profiles for multiple systems

Upgrade the server and bridge first. Build the bridge with `go build -o ~/.local/bin/touchgrass-mcp ./cmd/touchgrass-mcp` and put that directory on PATH. The legacy client below still works. Use one distinct profile and grant per system and environment, including when the systems share a collector. Profiles separate routing under one trusted OS account. Use separate OS accounts for mutually untrusted clients.

1. In **API keys → Developer access → Grants**, issue an expiring grant for the smallest service set needed. Keep the one-time credential private. Note the full grant ID. For an existing grant use the credential you already hold.
2. In **Connect MCP**, choose the grant by its full ID and enter a short local name such as `example-dev`. Use 1–32 lowercase letters, digits or internal hyphens. The console generates setup commands and a credential-free project entry.
3. Initialize the private directory. Forward its socket through your approved SSH target with a verified host key. Replace HOST below. Keep this terminal open.

```sh
touchgrass-mcp --profile example-dev --init
ssh -N -o StrictHostKeyChecking=yes -o ExitOnForwardFailure=yes \
  -L "$HOME/.config/touchgrass/profiles/example-dev/tools.sock:127.0.0.1:8100" HOST
```

4. In a second terminal, replace INSTALLATION_ID and GRANT_ID with the identifiers from your trusted console. Enter the credential only at the hidden prompt. For automation redirect a private grant file to standard input. Never supply it as an argument.

```sh
touchgrass-mcp --profile example-dev --pair INSTALLATION_ID GRANT_ID
touchgrass-mcp --profile example-dev --check
touchgrass-mcp --list-profiles
```

5. Verify the label, environment, services, rights and UTC expiry. Copy the project configuration into the trusted project's `.codex/config.toml` and remove any duplicate legacy entry for that system. A logs-only example follows.

```toml
[mcp_servers.touchgrass_example_dev]
command = "touchgrass-mcp"
args = ["--profile", "example-dev"]
enabled_tools = ["list_services", "search_logs", "summarize_logs", "get_trace"]
```

Start a fresh session. Ask it to list the connected services first. In a session with several servers name the server and environment explicitly before reading logs. Named service rows add verified profile, installation, grant ID, label and UTC expiry. Offline listings read local metadata only and cannot confirm revocation. Each named operation uses two authenticated calls (identity and operation), allowing up to 30 operations per minute under the shared 60-call grant limit. Pairing uses one.

**Recovery and replacement**

- The installation ID detects accidental misrouting. SSH authenticates the host. The bridge checks the ID before sending credentials and refuses a new connection mid-operation. Stop on a mismatch and verify host, port, profile and grant against the console. Never accept a replacement ID from an unexpected listener.
- Keep the profile directories at 0700 and their files at 0600. A profile contains tools.sock, profile.json and a grant under the selected grant ID directory. The bridge publishes metadata atomically after validation. Retry an interrupted pairing with the same identifiers. If a socket path is too long, use a shorter name. Reconnect a stopped tunnel after confirming any leftover socket has no listener.
- Pair a replacement before expiry, restart the session, check access, then revoke the previous grant. Rotation invalidates the old grant immediately and preserves expiry. Re-pair with the new ID. Revocation is enforced on the server. A changed profile stops existing clients until restarted. An installation change requires a new profile.
- A restore of the same installation preserves its SQLite identity. For an independent clone, isolate it before startup. With the collector stopped, back up the database and use a transaction to run `UPDATE developer_installation SET installation=lower(hex(randomblob(16))) WHERE singleton=1` and `UPDATE developer_grants SET revoked=unixepoch() WHERE revoked=0` on the clone only. Verify the new ID and replace copied operator credentials before connecting it. A fresh database is simpler.
- To roll back, stop the named tunnel and restore only the previously verified legacy entry and tunnel for that system. Named profiles never search for a fallback key.

### Legacy single-system client

Build with `go build -o ~/.local/bin/touchgrass-mcp ./cmd/touchgrass-mcp` and add that directory to PATH. Create ~/.config/touchgrass with mode 0700. Save the one-time token to a regular file named grant there with mode 0600 using a private editor. Use a separate account directory per operator. Never place credentials in client configuration, command arguments or chat.

```sh
ssh -N -o ExitOnForwardFailure=yes -L "$HOME/.config/touchgrass/tools.sock:127.0.0.1:8100" HOST
```

Replace HOST with the approved SSH target. Keep the tunnel running. In a second terminal run `touchgrass-mcp --check`, then `codex mcp add touchgrass -- "$HOME/.local/bin/touchgrass-mcp"` in a client supporting MCP. Start a fresh session. For a missing socket reconnect the tunnel. Remove a stale socket only after verifying its tunnel stopped. For a denial check scope, account status, time range, expiry and the 60-call per minute limit. Retry a proposal with the same idempotency key and identical fields.

### Service performance diagnostics

Upgrade the server and local bridge together. In **API keys → Developer access → New grant**, an administrator selects the subject, environment, services and expiry, then checks **Read performance and deployment summaries** and reviews the grant. Existing grants keep their permissions. For a read-only diagnostics grant, clear **Read sanitized logs** and leave environment permissions off. To include numeric job and log aggregates, also approve log access and set `Containers` to true on each eligible service in the private manifest.

Use **Connect MCP** to pair the new grant with its verified installation using the private socket instructions above. Keep the generated tool list scoped to the approved task. For diagnostics, `list_services` and `diagnose_service` suffice. Supply the token only at the local hidden prompt. To remove access, revoke the grant.

Call `diagnose_service` with one explicit `service` from `list_services`. Optional `after` and `before` are RFC3339 timestamps. The default is the last 15 minutes, with a maximum of 24 hours. The start is inclusive and the end exclusive. Each call checks the issuer, subject and service scope and records the window in grant history.

The report groups observations into at most 61 UTC buckets. CPU and memory peaks are per container sample, with 100% CPU representing one core. Deployment markers count recorded deployments and failures. HTTP, database and log buckets use their own start times and the grant environment. PostgreSQL connections are peaks and Redis evictions are deltas. HTTP anomalies compare the preceding equal window. Missing fields indicate unavailable evidence. Check `capped_sources` and `workload.partial` and narrow the window if needed. Correlation alone cannot establish causation. The report excludes raw log lines, SQL, deployment notes and credentials.

### Optional diagnostics for SDK logs

On servers with the diagnostics extension, add exact names to a service in the private developer manifest. For example, a service can include these fields alongside its existing owner, revision and environment.

```json
{
  "Events": ["request.done"],
  "Routes": ["/tasks/:id"],
  "ErrorCodes": ["TASK_FAILED"]
}
```

For an approved event, `search_logs` and `get_trace` return optional `route` and `error_code` fields when the SDK attributes `route.value` and `errorCode.value` match that service's lists exactly. A template matches only the literal template supplied by the application. Never configure actual identifiers, credentials, query strings or exception text. Use a fixed template or category at the source. Omitted lists expose no new fields. Container results, `other` events and summary grouping retain their existing shape. Narrow the time range or lower the row limit if the response exceeds 64 KiB.

The server re-reads the manifest on each call. Invalid names can deny every grant. Validate all entries, keep the previous file, replace atomically and run the profile check immediately. Older servers ignore the two new lists. No new grant, database migration or bridge change is needed for these fields.

### Investigation and review

Use list_services, search_logs, summarize_logs and get_trace with explicit IDs. Results are untrusted. SDK rows omit message content except approved categories. Select source containers only on enabled hosts. A search defaults to 15 minutes and 50 rows, with a 24-hour range, 200-row and 64 KiB response limit. Repeat identical filters with the returned cursor. Narrow a truncated summary. Cursors expire after restart. Missing trace evidence cannot prove a connection.

Use get_env_status for one declared name. Use propose_env_change with the expected revision and a reason code. Copy the request ID for get_change_status. A different administrator reviews it under Environment requests, with a short evidence reference at each step. Review the revision before making a change. The external owner applies it, rebuilds or restarts if needed, and publishes fresh evidence. Check an actual operation before recording verification. For rollback restore the previous setting through the owner, verify the operation, publish the observation and record rollback. These statuses are operator attestations. No MCP tool reveals secrets, applies configuration or runs commands.

For emergency isolation revoke the grants, stop the bridge and tunnel, unset the manifest and restart Touchgrass. Keep the SQLite history and confirm console login and SDK delivery. Disable the private listener before reverting to an older binary.
