# AGENTS.md — touchgrass

touchgrass is an open-source, self-hosted server-management platform:
blue-green deploys, container metrics + alerts (view-only), and
Sentry-style error tracking unified with log search. Single Go binary
(UI embedded) + single SQLite file. Full context: `BRD-touchgrass.md`.

## Project-agnostic boundary (binding)

Touch Grass is a general open-source product, not a Ticketnation component.
Ticketnation is a dogfood deployment and test fixture only. New features must:

- Avoid branching on a customer, repository, service ID, compose project,
  domain, route name, or provider name.
- Express deployment-specific behavior through stored service configuration,
  narrow interfaces, adapters, or documented extension points.
- Prefer standards-based integrations and provider-neutral contracts. A
  vendor adapter may implement a contract, but must not define core behavior.
- Keep monitored applications optional and fail-open. Touch Grass must not
  require an application-specific API, schema, credential, or release process.
- Include at least one generic/non-Ticketnation fixture or test for reusable
  behavior. Ticketnation-only evidence does not prove a feature is portable.
- Keep product configuration names generic. Project-specific examples belong
  in examples, deployment overlays, runbooks, or validation evidence—not core
  defaults or business logic.

Historical specs and evidence may name Ticketnation because it is the first
production deployment. Those references are context, not an architectural
dependency or permission to add a project-specific code path.

Before any Go coding, review, debugging, troubleshooting, or setup task, load the `samber/cc-skills-golang@golang-how-to` skill first — it routes to whichever other Go skills the task needs.

## Backup and release standards

When changing a deployment, backup job or retention policy, follow the
[recovery checklist](docs-site/databases.md#release-recovery-checklist).
Keep enforcement in the project's release tooling. Monitoring must remain optional.

- Record the recovery owner, acceptable data loss and downtime, storage
  location, free-space floor, backup schedule, retention and restore procedure.
  Confirm the storage policy before copying data off the host.
- For PostgreSQL, schedule logical backups away from builds and traffic peaks.
  Pair continuous WAL archiving with tested physical base backups. Give each
  backup set one scheduler and one retention owner. Limit CPU and I/O.
- Skip a fresh dump only for a proven code-only release or compatible rollback
  with current restore evidence and a verified recovery point. Compare live
  and candidate migration inputs and the database ledger. Check for data
  changes outside migrations. A source diff alone is insufficient.
- For migrations, bulk repairs, financial changes or uncertainty, require a
  fresh verified backup before writing. Stop if protection fails. Preserve
  incident copies, the last recoverable chain and the previous working image.
- Test isolated restore, missing WAL, stale backups, disk pressure and
  application rollback. Never rewind a live database as a release test.
- Compare equivalent full release cycles in Fleet and Performance. Record
  phase durations, CPU averages and peaks, sample interval, disk headroom,
  health checks and rollback evidence. Flag missing samples and redact secrets.

## Required Go skills

Beyond routing, these always apply to Go work here: `golang-project-layout`,
`golang-code-style`, `golang-naming`, `golang-error-handling`,
`golang-testing`, `golang-lint`. Load task secondaries per the
`golang-how-to` table (DB → `golang-database`, goroutines →
`golang-concurrency` + `golang-context`, audit → `golang-security`).

## Stack

- Go control plane, module `github.com/oralecarlangelo/touchgrass`
- SQLite via pure-Go driver (no CGO), versioned SQL in `migrations/`
- HTTP: stdlib `net/http` + Go 1.22 ServeMux; SSE for live streams
- UI: React + Vite + Tailwind SPA in `web/`, embedded from `web/dist`
- SDK: TypeScript `@touchgrass/node` in `sdk/node/` (zero-dep, fail-open)
- Logging: `log/slog` JSON to stdout; `samber/oops` for production errors
- Lint: `golangci-lint`; `.golangci.yml` is the source of truth

## Layout (summary)

`cmd/touchgrass/` (thin mains) · `internal/{http,service,store,docker,
probe,notify,config,model,secret,authz}` · `web/` · `sdk/node/` · `migrations/` ·
`docs/` · `scripts/`. `internal/secret` is the AES-GCM envelope for the
env pillar (ADR-0012); plaintext never leaves request scope.
`internal/authz` is the access policy (ADR-0014): every new `/api/`
route is a row in `internal/http/routes.go` naming its capability. Full standard: `docs/PROJECT_STRUCTURE.md`.
System design: `docs/ARCHITECTURE.md`.

Rules: mains parse flags, wire deps, call `Run()` — no business logic.
Business logic in `internal/`. No `pkg/` until external consumers exist.

## Commands

`Makefile` is the source of truth (created in Phase 0). Expected targets:

```bash
make build      # go build ./...
make test       # go test ./...
make test-race  # go test -race ./...
make test-int   # go test -tags=integration ./...
make lint       # golangci-lint run ./...
make lint-fix   # golangci-lint run --fix ./...
make fmt        # golangci-lint fmt ./... (gofmt/gofumpt/goimports)
make vet        # go vet ./...
make run        # go run ./cmd/touchgrass serve
make migrate    # go run ./cmd/touchgrass migrate up
```

CI runs vet + lint + test (`-race`) + build. A pull request tests only the
packages its diff affects; a push to `develop`/`main` runs the full suite.
Keep every one green. `make test-affected` is the local equivalent (see
Testing).

## Go conventions (musts)

Style (`golang-code-style`, `golang-naming`):

- `gofmt`/`gofumpt` clean; break >120 cols at semantic boundaries; 4+
  call args go one per line; ≤4 params or use an options struct
- `:=` for non-zero, `var` for zero values; init slices/maps non-nil
  (`[]T{}`, `map[K]V{}`); field names in all composite literals
- Early return, no `else` after return, `switch` over if-else chains,
  named booleans for 3+ operand conditions, `ctx` first param
- MixedCaps always; packages lowercase singular, no stutter
  (`http.Client`, `user.New()`); `is`/`has`/`can` bool fields;
  `Err*` vars / `*Error` types; acronyms all-caps (`URL`, `HTTPServer`);
  iota enums start with an `Unknown` sentinel at 0
- Unexport aggressively; no dot imports; blank imports only in
  `main`/tests; one primary type per file

Errors (`golang-error-handling`):

- Check every returned error — never discard with `_`
- Wrap with context: `fmt.Errorf("doing thing: %w", err)`; lowercase,
  no punctuation (acronyms lowercase too)
- Log OR return, never both; `%w` internally, `%v` at system boundaries
- `errors.Is`/`As` for inspection, `errors.Join` for independent errors
- No `panic` for expected conditions; never expose internals to users

Lint (`golang-lint`):

- Run `golangci-lint run ./...` after every significant change
- `//nolint:<linter> // reason` — name + justification mandatory;
  never suppress security linters without a strong reason

## Testing (`golang-testing`)

**Test what the change affects, not everything, every time.** The full
suite takes minutes and most changes touch a few packages.

- While you work, and before each commit: `make test-affected`. It runs
  `scripts/affected-packages.sh`, which takes every package with a
  changed file (any file: SQL, fixtures and embedded assets count, not
  only `.go`) and adds every package that depends on one of them, then
  tests exactly those. Editing `internal/secret` tests `secret`,
  `service`, `http` and `cmd/touchgrass`; editing `internal/model` tests
  most of the tree; a docs-only change tests nothing.
- `BASE=<ref> make test-affected` compares against another base; the
  default is `origin/develop`. Uncommitted and untracked files count.
  `scripts/test-affected.sh origin/develop -race` passes extra flags.
- The selection answers `ALL` when `go.mod`, `go.sum`, the `Makefile`,
  `.golangci.yml`, a workflow or the script itself changed, and the full
  suite runs.
- Run the full suite (`make test`, plus `-race` on the packages you
  touched) **once, before you open or update a pull request**, not per
  commit. CI makes the same split: affected packages on a pull request,
  everything on the push to `develop`, so a cross-package break the
  selection missed is still caught before a release.
- Do not narrow further by hand (`-run`, one package) as your final
  check: reverse dependencies are how a store change is caught breaking
  an HTTP handler.
- `web/`: `npx vitest run <path>` for the files you changed while
  working; the whole `npx vitest run` once before the pull request.

- Table-driven with named (lowercase) subtests; `foo.go` → `foo_test.go`
  in the same order as the source; assert behavior, not internals
- testify as helpers only; build `assert.New(t)` inside each subtest
- `t.Parallel()` where independent; `//go:build integration` for DB /
  Docker tests; `goleak` in goroutine packages; `httptest` for handlers
- Fast unit tests (<1ms); coverage is a gap finder, not a target

## TypeScript side (`web/`, `sdk/node/`)

- `npm run verify` (type-check + lint) clean; Vitest for SDK and complex UI logic
- SDK is zero-dependency and fail-open: async, no sync IO, guarded init —
  an SDK failure must never break or slow the host app

## Git

- `develop` is the default branch; PR `develop` → `main` for releases
- Conventional Commits; small focused PRs
- Never merge to `main` without explicit user confirmation

## Voice

Professional

## Docs index

- `BRD-touchgrass.md` — requirements, pillars, acceptance criteria
- `16-custom-deploy-manager-scope.md` — phased build plan
- `deployment-overview.md` — TicketNation as-is reference
- `docs/ARCHITECTURE.md` — system design
- `docs/PROJECT_STRUCTURE.md` — folder structure standard
- `docs/adr/` — architecture decision records (from Phase 0)
