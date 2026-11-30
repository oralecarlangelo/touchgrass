# Environment & secrets

Each managed service can own one runtime env file (for example
`/opt/acme/env/api.env`) that touchgrass renders, validates, writes,
and rolls back. Values are encrypted at rest in the touchgrass
SQLite file, secrets are masked everywhere in the UI and API, every
reveal is audited, and every apply leaves a revision you can return to.

## Key custody

The pillar is **off until you give it a key**. Generate one and keep
it outside the SQLite file and its backups:

```bash
sudo install -d -m 0700 /etc/touchgrass
head -c 32 /dev/urandom | sudo tee /etc/touchgrass/env.key >/dev/null
sudo chmod 0600 /etc/touchgrass/env.key
export TOUCHGRASS_ENV_KEY_FILE=/etc/touchgrass/env.key
```

| Variable                  | Meaning                                                                                  |
| ------------------------- | ---------------------------------------------------------------------------------------- |
| `TOUCHGRASS_ENV_KEY_FILE` | Path to 32 raw bytes or 64 hex characters. Mode **must** be `0600`; the binary refuses otherwise |
| `TOUCHGRASS_ENV_KEY`      | 64 hex characters inline — development only                                              |

Values are sealed with AES-256-GCM, a fresh random nonce per value, and
the service id plus key name as associated data, so a ciphertext moved
to another row fails to open. Each row records `key_id` (the first 8 hex
characters of SHA-256 of the key) so a future rotation can tell old
rows apart. Without a key every env route answers 503 `env_key_missing`
and `GET /api/services/{id}/env` reports `configured:false,
reason:"key_missing"`.

Losing the key loses every stored value: the file on disk still works,
and `import` rebuilds the store from it, but revisions and pending
changes are gone. Back the key up separately from `touchgrass.db`.

## Configure a service

Admins open **Services → Edit config** (or **Environment → Edit
config / Env target**) to set the target with form fields or edit the
whole config as JSON. Every save is validated — strategy fields,
executable scripts, an absolute `target.path`, a `user[:group]` owner,
an octal mode, one-line commands, an http(s) `probe_url` — and audited
as `service_update` with the changed top-level keys (never values).
The same is `PUT /api/services/{id}/config` with `{"config": {…}}`.

### Detect it

**Detect** in the Edit config dialog (or `touchgrass env detect --service
api`) finds the file for you. It reads the compose files the service's
containers came from (their `com.docker.compose.project.config_files`
label, else the default names in `compose_dir`), takes each `env_file`
entry, and expands `${VAR:-default}` from the project's `.env`. It reads
no env values and saves nothing.

- If touchgrass can read and write the file, the proposal is a plain
  target with the file's current owner and mode.
- Otherwise it proposes `read_cmd`/`write_cmd` through the shipped
  `env-file.sh` adapter, plus the two one-time host steps: installing
  the adapter and a sudoers grant pinned to that exact file. The adapter
  keeps the existing owner, group and mode, keeps a `.bak`, and refuses
  empty input.
- When compose files are unreadable or use variables it cannot
  resolve, fill in the path and choose **Check this path** (or pass
  `--path`).

On the host, the whole onboarding is:

```bash
touchgrass env detect --service api           # review the proposal and setup lines
# run the printed setup lines once, as an administrator
touchgrass env detect --service api --save    # audited as service_update
touchgrass env import --service api           # keep every existing key
```

The `env` block sits in the service's config JSON beside its strategy
fields:

```json
"env": {
  "target": { "path": "/opt/acme/env/api.env", "owner": "acme-ops", "mode": "0600" },
  "validate_cmd": "/opt/acme/bin/validate-env.sh --root /opt/acme/env",
  "restart_cmd": "/opt/acme/bin/restart-active.sh api",
  "read_cmd": "",
  "write_cmd": "",
  "probe_url": "http://127.0.0.1:8080/__release",
  "probe_timeout_secs": 120,
  "sudo": true
}
```

- `target.path` must be absolute. `owner` and `mode` apply to the
  written file (`mode` defaults to `0600`).
- `validate_cmd`, `restart_cmd`, and `probe_url` are each optional;
  an empty one skips that step and the run log says so. Commands are
  split on whitespace — no shell quoting.
- The validator receives the **candidate** file path as its last
  argument and as `TOUCHGRASS_ENV_CANDIDATE`, plus
  `TOUCHGRASS_ENV_TARGET` and `TOUCHGRASS_ENV_SERVICE`. Exit non-zero
  to reject; print `INVALID <service>:<KEY>: <reason>` lines and the UI
  marks those keys as required.
- `sudo: true` runs every file operation and command through
  `sudo -n`; grant the touchgrass user a NOPASSWD rule for `sh`, `mv`,
  `rm`, `cat`, `test`, `env`, and your two scripts. Alternatively leave
  `sudo` false and spell `sudo` inside each command string.
- `read_cmd` and `write_cmd` are optional adapters for hosts that own
  the install themselves. With `write_cmd`, apply pipes the rendered
  file to the command's stdin instead of writing `target.path`; the
  command owns ownership, mode, atomic install, and any extra
  validation, and a non-zero exit fails the run at the write step with
  its output as `validation_lines` (nothing is restored — the command
  never installed the file). A later restart or probe failure replays
  the previously applied revision through `write_cmd`. With
  `read_cmd`, import parses the command's stdout instead of reading
  `target.path`. Every command receives `TOUCHGRASS_ENV_TARGET`,
  `TOUCHGRASS_ENV_SERVICE`, and (for validate/write/restart)
  `TOUCHGRASS_ENV_CANDIDATE` and `TOUCHGRASS_ENV_RUN`.

## Import an existing file

Onboarding reads the file already on the host into the store as
*applied* entries and records it as the first revision:

```bash
touchgrass env import --service api          # or POST /api/services/api/env/import
```

Keys whose names contain `KEY`, `SECRET`, `TOKEN`, `PASSWORD`, `PASS`,
`DSN`, or `PRIVATE`, and `URI`/`URL` values that embed credentials,
default to secret. Flip the flag per entry afterwards if the guess was
wrong. Import refuses with 409 `env_has_entries` when the store already
holds entries; pass `{"replace": true}` (or `--replace`) to overwrite.

**Import before the first apply.** An apply renders the whole file
from the store. Until a service has imported or applied once, apply
answers 409 `env_import_required` whenever the target already holds a
`KEY=VALUE` line, and the Environment tab blocks Apply with an *Import
the host file* prompt. A missing or key-free target applies normally.
The check fails closed: a target that exists but cannot be read counts
as holding keys, so fix read access (or `read_cmd`) and import.

## Change values

Changes are **staged**: `PUT /api/services/{id}/env/entries/{KEY}` with
`{"value": "...", "is_secret": true}` and `DELETE …/entries/{KEY}`
record pending adds, changes, and removals without touching the file.
The env view shows each entry's state (`applied`, `added`, `changed`,
`removed`) and `pending_count`; a changed non-secret entry also carries
`applied_value` so the UI can offer undo. `GET …/env/diff` lists the
pending keys and, for a user who may apply, `rendered_sha256`: the
SHA-256 of the file an apply would write. `POST
…/env/discard` drops everything pending; deleting a key that was only
ever staged (`added`) drops the staged add outright.

Keys match `^[A-Z_][A-Z0-9_]*$`. Values are UTF-8 without newlines, up
to 64 KiB, and are written raw — quote them yourself if your loader
needs quotes.

Secrets never come back from the view: `value` is `null` and `masked`
is `true` for admins and viewers alike, and `applied_value` is never
present for them. An admin can call `POST …/entries/{KEY}/reveal` (10
per minute per user; a 429 carries `Retry-After`); each call writes an
`env.reveal` audit row naming the key.

## Proposals from developers

A user with the `developer` role can stage env changes for the services
in their scope. They cannot apply them: an admin does. This lets the
people who write a service prepare a config change without holding its
secrets or the power to restart it with a new file.

A developer may:

- add a key that does not exist yet;
- change or remove a key that is **not secret**;
- replace or withdraw their own pending change (stage the applied value
  again, or delete a key they added).

A developer may not:

- stage, remove or re-flag a key that is flagged secret, whether the
  flag is on the applied entry or on a pending one;
- set `is_secret` on anything, including a new key. A value a developer
  stages is plain text that everyone with access to the service can
  read, so secrets are added by an admin;
- change a key that carries someone else's pending change;
- apply, discard, import, reveal, or roll back a revision.

| Request by a developer | Answer |
| --- | --- |
| `PUT …/entries/{KEY}` for a new or non-secret key, `is_secret` false or absent | 200, the entry with `state` and `updated_by` set to the developer |
| `PUT` or `DELETE …/entries/{KEY}` on a secret key, or any `PUT` with `is_secret: true` | 403 `env_secret_restricted` |
| `PUT` or `DELETE …/entries/{KEY}` on a key with another user's pending change | 409 `env_pending_by_other` |
| apply, discard, import, reveal, revision rollback | 403 `forbidden` |

The refusal for a secret key is the same response, and the same
`env.stage` audit row (result `failure`, detail `refused secret KEY`),
whatever value was sent. It is decided from the secret flags
alone, before the value is looked at, so it cannot be used to test a
guess against a secret.

Readers who cannot apply (viewers and developers) do not receive
`rendered_sha256` in the diff or in the revision list. With every other
value known, that digest would let a short secret be confirmed offline.

**Applying a proposal is a review step.** An env value can change what a
service runs or where it connects: an interpreter option, a preload
path, a database or webhook URL pointed somewhere else. The env view
shows who staged each pending entry (`updated_by`); read each proposed
value before you apply. To make sure you apply what you read, send the
digest from the diff with the apply:

```bash
# GET  …/env/diff   -> {"added":["FEATURE_X"],…,"rendered_sha256":"9f2c…"}
# POST …/env/apply     {"confirm":"api","summary":"enable feature x","rendered_sha256":"9f2c…"}
```

If anything was staged in between, the apply answers 409
`env_pending_changed` and nothing runs. The console always sends it.

Before you give a developer a service, check its secret flags. Import
guesses them by name; a key that should be secret and is not flagged is
readable by everyone in scope and changeable by a developer.

## Apply

```bash
touchgrass env apply --service api --summary "rotate DB password"
# or POST /api/services/api/env/apply {"confirm": "api", "summary": "..."}
```

`confirm` must equal the service name. An optional `rendered_sha256`
(from `GET …/env/diff`) makes the apply refuse with 409
`env_pending_changed` if the pending set changed after you read it. The run returns `202 {run_id}`
and then:

1. **render** — header `# managed by touchgrass — do not edit`, then
   `KEY=VALUE` lines sorted by key, LF endings — to a temp file beside
   the target with the configured mode and owner;
2. **validate** — `validate_cmd` against the candidate (60 s); failure
   deletes the candidate, stores the output as `last_validation`
   (with `missing_required` parsed from a `missing required keys: A, B`
   line), and fails the run with `env_validation_failed`;
3. **write** — atomic rename over the target, keeping one `.bak`;
4. **restart** — `restart_cmd` (10 min, lines streamed);
5. **probe** — `probe_url` until it answers 200 (default 120 s);
6. **done** — a new revision snapshots every entry, pending entries
   become applied, and `env.apply` is audited with the key names.

If restart or probe fails the `.bak` goes back, `restart_cmd` runs
again, the run is marked failed with `restored: true`, and
`env.apply_failed` is audited. Progress streams on `GET /api/events`
as a named `event: env.apply` whose data carries `type`, `run_id`,
`service_id`, `step`, `message`, and `at`. `GET …/env/runs/{run_id}`
returns `{run_id, status: running|succeeded|failed, steps: [{name,
status, message, at}], error?, validation_lines?, restored?,
started_at, finished_at?}`. One run per service at a time (409
`env_apply_in_progress`); while one runs the view reports
`apply_in_progress: true` and `active_run_id`.

## Roll back

`GET …/env/revisions` lists revisions newest first with the keys each
one added, changed, or removed (and, for a user who may apply, each
file's `rendered_sha256`). `POST …/env/revisions/{rev}/rollback
{"confirm": "api"}` stages that snapshot as pending — so the diff shows
exactly what will change — and runs the same apply pipeline. The
result is a new revision, so history only ever grows.

## CLI

For installers and break-glass work the binary carries thin
subcommands that use the same service layer, key, and audit trail
(actor `cli:<os user>`):

```bash
touchgrass env import --service api [--replace]
touchgrass env set --service api [--secret] DATABASE_URL=postgres://...
touchgrass env apply --service api [--summary TEXT]
```

They need `TOUCHGRASS_DB` and the key variable in the environment and
run against the database directly; stop nothing, but avoid running
`apply` from two places at once.

The server can stay up while they run. A command is a second process
on the same SQLite file, so each of its writes waits for the server's
current write to finish (up to 30 seconds). If one still fails with
"another touchgrass process held the SQLite write lock", run it again;
see [Troubleshooting](/troubleshooting) when it keeps happening.

## The Environment tab

Open a service and pick **Environment**. The fleet-level **Operations →
Environment** page lists every service with its status (up to date, changes
not applied, apply running, no target, no key) and links to the same tab.

### States you will meet

| What you see | Why | What to do |
| --- | --- | --- |
| **Configure the env target** | The service config has no `env.target` | Admins see the exact JSON to add; reload the tab afterwards |
| **This host has no encryption key** | The server started without a key (`503 env_key_missing`) | Set the key on the host and restart touchgrass |
| **No entries yet** | Target configured, nothing tracked | **Import the current file** reads what is on the host; secret-looking keys are marked secret by name |
| **An apply is running** | Another session (or this one) started an apply | The table is read-only; the live progress is pinned at the top |
| Read-only account | You are a viewer | You see keys, plain values and the pending summary with who staged it; no edits, no reveal |
| **You can propose changes** | You are a developer | You can add a key and change or remove a plain one. An admin applies. Secret rows show **Admin only** |

### Entries

Each row shows the key (monospace), its value, who changed it and when
(hover for the full timestamp), a `required` badge when the validator asks
for the key, and a state chip once a change is staged: **Added** (green),
**Changed** (amber), **Removed** (red, struck through). The same colour runs
down the left edge of the row so a staged change reads like a diff.

- **Search** by key substring (press `/` to focus), filter **Pending**,
  **Secrets**, **Required**, sort by key or last updated.
- **Edit** a plain value inline: Enter saves, Esc cancels. Saving stages the
  change; nothing reaches the host yet.
- **Secrets** are always shown as `••••••••`. Admins can reveal one for
  20 seconds (it re-masks on its own) or copy it to the clipboard without
  showing it. Every reveal is audited and rate limited; after a `429` the
  eye shows a countdown. Viewers never see a reveal control.
- **Mark as secret / plain** toggles masking. Going from secret to plain
  reveals the value to your browser first.
- **Remove** stages a removal. **Undo** reverts a staged add or removal; a
  staged change to a secret cannot be undone row-by-row (the applied value
  never reaches the browser) — discard all changes instead.

### Adding entries

The row above the table stages one entry: key, value, secret toggle,
**Stage**. A developer sees key, value and **Propose**: no secret toggle
and no bulk paste, and a warning if the name looks like a secret. Keys follow `^[A-Z_][A-Z0-9_]*$`; values are a single line. The
secret toggle pre-selects itself for secret-looking names (`*_KEY`, `*_SECRET`,
`*_TOKEN`, `*PASSWORD*`, …).

Paste one or many `KEY=VALUE` lines into the key field and the **Paste .env
lines** sheet opens: comments and blank lines are dropped, quotes are
unwrapped, inline comments stripped, duplicates and invalid keys are flagged,
and you accept or skip each line (and flip its secret flag) before staging.
This is how a batch of payment keys lands in one go.

### Review and apply

While staged changes exist, a bar stays at the bottom: `3 changes not
applied · 1 added · 1 changed · 1 removed · Staged by sam (2), ana (1)`.
An admin sees **Review & apply** and **Discard** (confirmed) there;
everyone else sees **Awaiting an admin**.

**Review & apply** shows the server-side diff as three lists with the
author beside each key, a warning when someone else proposed any of
them, a summary
field prefilled from the keys (`Rotate GCASH_KEY; Add SMTP_HOST`), the five
steps the apply will run — render → validate → write → restart → probe — and
the confirmation gate: type the service name exactly, the same gate a
cutover uses. Apply stays disabled until the name matches. If someone
stages another change while the dialog is open, the apply is refused,
the list reloads, and you review again.

On acceptance the dialog becomes a **progress view** pinned above the table:
a vertical stepper driven by the live `env.apply` events (polling takes over
if the stream drops), the log lines, and elapsed time. On success the table
reloads and a toast confirms. On failure the failing step is highlighted, the
validator's output is shown verbatim, you are told whether the previous file
was restored, and **Retry** reopens the review — staged changes stay staged.

### Revisions

**Revisions** opens a drawer listing every applied file, newest first, with
summary, author, time, the added/changed/removed counts, a **current**
badge and, for admins, the first eight characters of the rendered file's
SHA-256. **Roll back
to this** uses the same typed-name gate and the same progress view.

### Validation

Above the table: the last validator result (passed/failed and when) and the
count of required keys. When the validator reports missing required keys, a
callout lists them with an **Add** shortcut that prefills the key.

### Keyboard and accessibility

`/` focuses search, Enter saves an inline edit, Esc cancels an edit, clears
the search, or closes any dialog or drawer. Every icon button carries an
ARIA label; dialogs trap focus; the table collapses to one card per entry
below 1024 px so the tab works on a tablet.
