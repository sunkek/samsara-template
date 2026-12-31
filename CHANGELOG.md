# Changelog

All notable changes to this project are documented here.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Fixed
- `make gen-env` stops if a file it would write already exists, unless
  `FORCE=1`. It used to replace every secret and hand-filled value without
  asking, and `make env-sync` told people to run it when one file was missing;
  that message now says how to add the file.
- The rate limiter could lose count of a caller behind a trusted proxy. There
  `c.IP()` returns a slice of a header buffer that Fiber reuses, and the limiter
  kept it as its map key; it now keeps a copy.
- A fork's committed Swagger spec now matches it. `bootstrap.sh` runs
  `go mod tidy` and regenerates `services/backend/docs` with the pinned swag;
  the template's spec names its definitions after the template's module path
  and lists every sample's endpoints, so every fork failed `check-api-docs`
  until someone ran `make gen-api-docs`.
- A database outage no longer signs people out. `/auth/refresh` answered 401 to
  any database error and had already spent the token, so the caller could not
  retry; it now reads the user first and answers 500. `/auth/login` answered
  "invalid credentials" during an outage and now answers 500 as well.
- `make check-api-docs` failed to fail: when swag itself errored, it printed
  "swagger docs are up to date" and exited 0. Both CI files also installed
  swag `v2.0.0`, which does not exist (v2 has only release candidates); they
  now pin `v2.0.0-rc6`, as do the README and the Makefile notes.
- The sample endpoints: `GET /notes/abc` and `GET /articles/abc` answered 500,
  because Postgres rejects an id that is not a UUID, and now answer 404. An
  empty list was returned as `null` and is now `[]`.
- The `articlestats` handler annotation named its response type by the
  template's module path, which broke Swagger generation in any renamed fork.
- Forks without the `article` samples no longer keep their leftovers: the
  article, cache and event metrics, the `ARTICLE_*`/`EVENTS_*` config (also in
  builds with Redis and RabbitMQ but no PostgreSQL, which prunes the samples
  too), and mentions in the `note` doc comment, `CONTRIBUTING.md`,
  `docs/ARCHITECTURE.md` and ADR 0003. ADR 0006, which records the sample
  split, is pruned with them. The `note` metric goes without `postgresql`.
- The `feature-matrix` job renders through `bootstrap.sh` and runs the
  fork's CI checks on each combination: golangci-lint at the pinned version,
  `check-api-docs`, a committed `go.sum`, and a search for references to the
  pruned samples.
- CI lints with golangci-lint v2.13.2 on both GitHub and GitLab. GitLab
  pinned v2.1, built with Go 1.24, which refuses to load the Go 1.26 module;
  GitHub ran whatever was latest. The backend passes the newer linter.
- Forks no longer replace each other's containers. Every fork's compose
  project was named after its directory, `infra`, and compose identifies its
  containers by project and service name, not `container_name`, so `make up`
  in one fork recreated a second fork's services with its own configuration.
  The project is now `my_project-<env>`. Service names now start with
  `my_project-` as well: they are DNS aliases on the shared `dev` network, and
  a bare `postgresql` there resolved to any fork's database. Existing forks
  need both changes; the data volumes are named per project and survive.
- `make up` and `make run` first remove the project's containers whose service
  no longer exists (`make remove-stale`). Renaming a service, as the change
  above asks of existing forks, leaves the old container holding its
  `container_name`; compose's `--remove-orphans` removes it concurrently with
  creating the replacement, which then fails on the name. `make up` now
  builds before that step, so a deploy stops the stack only for the swap.

### Security
- The backend builds with Go 1.26.10 (`toolchain` in `go.mod`, the GitLab CI
  image) and `golang:1.27.3-alpine` (Dockerfiles), past GO-2026-6809
  (`crypto/x509`) and the `net/http` and `net/textproto` advisories in
  go1.26.6 and golang 1.27.0. Dependabot does not report Go standard-library
  advisories; govulncheck does.
- Frontend dependencies updated past published advisories: vite 8.3.5,
  vitest and `@vitest/mocker` 4.1.12, undici 8.12.3, brace-expansion 5.0.12,
  source-map-js 1.2.2.
- `auth` login no longer reveals through its timing which emails are
  registered. An unknown email returned before any bcrypt work, in
  microseconds, while a wrong password took one bcrypt comparison, tens of
  milliseconds; the uniform error message hid the difference but the clock did
  not. The unknown-email path now compares against a dummy hash at the same
  cost, and `TestLogin` fails if the two paths drift apart again.
- `make secrets-remove-recipient` (`scripts/secrets.sh remove-recipient`):
  removing a recipient now also rotates each file's data key. Before this,
  `docs/SECRETS.md` said to drop the key from `.sops.yaml` and re-key, but
  `sops updatekeys` keeps the data key, so a removed operator could unwrap it
  from an old version in git history and read values written into the file
  afterwards with `sops set` or `sops <file>`, including the rotated ones.

### Added
- SOPS + age for the env files that hold production credentials: ciphertext under
  `env/sops/<env>/` is committed, plaintext under `env/<env>/` is git-ignored by
  directory, and `make secrets-check` fails if that is ever the other way round.
  `scripts/secrets.sh` (`init`, `encrypt`, `decrypt`, `check`, `add-recipient`,
  with `FILES=` to act on part of an environment) and `docs/SECRETS.md` carry it.
  Optional: a fork that deploys nothing can ignore it and keep using `gen-env`.
- `make env-add` / `make env-sync` (`scripts/env.sh`): add a variable to the
  template and to every environment in one step, re-encrypting whatever is
  committed, and fill in variables an environment is missing without touching
  the values it already has.
- `integration` CI job in both pipelines: the suite runs against a real Postgres
  with the migration chain applied, so the hand-written SQL of docs/adr/0005 is
  executed on every push rather than only on a laptop.
- `internal/integration/adapters_test.go`: the postgresql adapters themselves —
  round trips, the `pgx.ErrNoRows` → `e.NotFound` translation, the unique index
  on `users.email`, and the projection's `ON CONFLICT` upsert.
- Unit tests where coverage was reporting zero over real behaviour: the config
  loader and its `LogLevel` decoder, the auth HTTP handlers (including that the
  password hash never reaches the wire), and the article-stats domain and HTTP
  adapter.
- `secrets` and `shell` CI jobs: no plaintext env file is tracked, nothing under
  `env/sops/` is unencrypted, and `shellcheck -S warning` over every shipped
  script.
- `infra/OPERATIONS.md`: deployment (including the migrate-before-`up` ordering
  and why CI must not carry plaintext env files), backup and restore, and where
  to look for logs and health.
- `bootstrap.sh -y`: non-interactive — never prompts, and fails listing every
  missing required value instead. `-h` prints the flags and feature names
  (it used to print every comment in the script).
- `docs/BOOTSTRAP.md` (template-only): the exact `bootstrap.sh -y` command per
  common feature set, bootstrapping into an existing git repository, the steps
  after, and how to verify the fork.
- `<PREFIX>_FRONTEND_NGINX_PORT` (default 8080) publishes the stage/prod nginx.

### Fixed
- `bootstrap.sh -d <existing dir> -f` deleted the destination's `.git` (and its
  own `env/<env>/` dirs and `node_modules`) after copying, and the feature prune,
  empty-directory sweep and rename then ran over the destination's own files
  too. The fork is now built in a scratch directory and copied in once
  finished: nothing in the destination is deleted or rewritten except the
  same-named files the fork overwrites. A directory holding only `.git` needs
  no `-f`.
- `-m` (Go module path) is no longer required or prompted for without the
  `backend` feature.
- Forks' `shell` CI job ran `shellcheck … bootstrap.sh`, a file no fork has.
- Forks without `backend` lost `docs/SECRETS.md` (the whole `docs/` dir was
  pruned) while four files still linked it. It now ships in every fork.
- stage/prod nginx was published on the vite dev port: every `ports.env` sets
  `FRONTEND_PORT=5173`, so the compose default of 8080 never applied.
- `<!-- feat:else -->` was not recognised, so Markdown else branches were dropped.
- Frontend-only forks carried backend leftovers: the dev proxy target in the dev
  compose, Go/Swagger/migration lines in the PR template, gomod and backend
  Docker entries in Dependabot, a CLAUDE.md describing a Go backend, and
  backend/Postgres prose in `infra/OPERATIONS.md`.
- `index.html` linked a `/favicon.svg` that did not exist.
- Forks kept the other stack's `.gitignore` entries (Go binaries and workspace
  files without `backend`, `node_modules/`/`dist/` without `frontend`), and the
  prod compose's image-pinning note and proxy-trust comment named Postgres,
  Redis and the frontend nginx in forks without them.
- `POST-FORK.md` now says which features the fork kept and what to look for.
- `articlestats` read model returned an error for every non-empty projection:
  the `COALESCE` in its `SELECT` was unaliased, so the column came back as
  `coalesce` and matched no field. Found by the new adapter integration tests.

### Changed
- `README.md` describes the frontend as a starting point rather than a finished
  SPA — the build, the nginx image and its CSP, the tested dev proxy and the
  test harness are real; `src/` is a placeholder page. The depth is backend and
  infrastructure, and the README now says so.
- `SECURITY.md` points at GitHub private vulnerability reporting first, with
  email as the fallback.
- `AGENTS.md` and `CONTRIBUTING.md` list `golangci-lint` and the integration
  suite, both of which CI has been enforcing while the docs said otherwise.
- The `migrate/migrate` image is pinned to `v4.19.0` wherever it is invoked, so
  the Makefile and both CI pipelines cannot drift apart.

### Removed
- `scripts/postgresql_dump.sh` and `scripts/postgresql_restore.sh`: leftovers
  from another project (they referenced `biopunk_api` and `sber_knowledge_*`
  containers, a `scripts/env/dev.env` that does not exist here, and shipped into
  every fork unreferenced). `make pg-dump` / `make pg-restore` already do this
  correctly for this project.
- `make check-api-docs`, run in both CI files: regenerates the Swagger spec into
  a temp dir and fails if it differs from the committed one. The spec is
  committed because `Dockerfile.prod` copies `services/backend/docs` into the
  image, which makes it the kind of generated file that goes stale silently.
- Feature selection: `bootstrap.sh -F <features>` (and `scripts/apply_features.sh`)
  cuts a fork down to any subset of `backend`, `frontend`, `postgresql`, `redis`,
  `rabbitmq`, deleting the adapters, compose services, env vars, migrations, docs
  and CI jobs of everything else.
- `auth/adapter/memory`: in-process refresh-token denylist, used when a fork is
  built without Redis.
- `feature-matrix` CI job: renders every supported feature combination and checks
  that it builds, is gofmt-clean, and produces valid compose files.
- `scripts/features_test.sh`: unit tests for the feature renderer, run in CI.
- `feature-matrix` CI now builds the rendered frontend (`npm install` + `npm run
  build`) and covers the frontend-only and no-features combinations.
- `infra/OPERATIONS.md`: compose stacks, env-file generation and secret sharing,
  host ports, and the production hardening checklist, moved out of `CLAUDE.md`.
- `CONTEXT.md`: the project glossary, opinionated about which word to use where
  three different words in this repo mean "a unit of the system" (samsara
  component, Compose service, backend domain).
- `docs/adr/`: five architecture decision records covering feature rendering,
  domain-owned ports, no-op ports for optional infra, refresh-only token
  revocation, and hand-written SQL.
- `docs/FEATURES.md`: feature-marker syntax and the rules for editing a marked
  file, moved out of `AGENTS.md`. Removed from forks by `bootstrap.sh` along
  with the rest of the feature tooling.
- Tests at four previously uncovered seams: the auth middleware's public-prefix
  matching and Bearer handling, the per-IP rate limiter, `e.HTTPStatus`
  (exhaustive, now 100%), and the note HTTP handlers driven through the
  adapter's real route table.
- Frontend test runner: vitest + Testing Library on jsdom, wired into both CI
  files (`npm test`), with `test:watch` and `test:coverage` scripts.
- `POST-FORK.md`: `apply_features.sh` now names the documents whose prose this
  feature set cut, so a fork owner reviews those rather than re-reading
  everything. The baseline is the all-features render, so the template-only
  sections every fork loses are not reported as work.
- ADR 0006: three sample domains, one lesson each, and optional infra deleting
  its demo rather than degrading it.
- Dependabot config (`gomod`, `npm`, `github-actions`, weekly, grouped).
- CodeQL workflow (Go + JS/TS, gated on bootstrap).
- `make help` now lists `gen-env`, `gen-key-hex`, `gen-key-b64`, `ps`, `pull`,
  `restart-local` and `restart-local-v`, which it had never mentioned — including
  `gen-env`, which the first-run sequence depends on.
- `govulncheck` step in backend CI.
- Committed `services/frontend/package-lock.json` for reproducible installs.

### Fixed
- `make gen-api-docs` generated an empty `paths: {}`: swag was pointed at
  `./cmd/main`, which holds the general API info but none of the route
  annotations — those live on the handlers in `internal/domain/*/adapter/fiber`,
  and swag walks only the tree it is given. It now searches the module root with
  `-g cmd/main/main.go`, and emits JSON+YAML only, since the server serves
  `docs/swagger.json` as a static file and the generated `docs.go` would pull
  `swaggo/swag` into the module for nothing.
- The per-IP auth rate limiter was one shared bucket in the stage and prod
  stacks. Every request arrives through nginx and no proxy trust was configured,
  so `c.IP()` returned nginx's address for all of them: ten login attempts from
  anyone locked the whole `/auth` group for everyone, and there was no
  per-attacker brute-force protection at all. `Fiber.TrustProxy`,
  `TrustedProxies` and `TrustProxyHeader` are now wired through to samsara and
  enabled in the stage/prod compose files. nginx now *overwrites*
  `X-Forwarded-For` rather than appending, because the backend reads the
  left-most entry and an appending chain would let a client forge it.
- Refresh-token rotation was not atomic: `IsRevoked` then `Revoke` are two
  round-trips, so two concurrent uses of a stolen token both passed the check
  and both minted a valid pair. The `Revoker` port gained `Claim` — Redis
  `SET NX`, or an insert under the memory adapter's lock — and a concurrency
  test that fails 16/16 against the old sequence.
- The `notestats` consumer ran projection writes on `context.Background()` with
  no deadline, and requeued failures instantly: a database outage became a hot
  nack/redeliver loop. Writes are now bounded and a failed delivery pauses
  before returning.
- A fork rendered without `frontend` shipped a README promising "paired with a
  React/Vite SPA" and telling the reader to run `./bootstrap.sh`, which
  bootstrap had just deleted. The intro is now gated per app shape.
- `bootstrap.sh` left template-maintenance material in the fork with nothing to
  point at: the template's own `CHANGELOG.md`, ADR 0001 (the feature renderer),
  and an issue template instructing reporters to run `bootstrap.sh`. All three
  are now removed or amended.
- A failed login returned 403. It is an authentication failure, so it is now
  401 via a new `e.Unauthorized`; `e.Forbidden` keeps its meaning of an
  authenticated caller denied access.
- A password over bcrypt's 72-byte limit returned 500 rather than 400.
- Malformed request bodies returned 500 on every handler — unauthenticated
  input driving the 5xx error rate. Now 400.
- `.gitlab-ci.yml` drifted from `.github/workflows/ci.yml` while three documents
  claimed they were in sync: node 22 vs 26, `npm install` vs `npm ci` despite a
  committed lockfile, and no `govulncheck`. Fixed, and the rule now states its
  one real exception (template-maintenance jobs are GitHub-only).
- `features.awk` set `seenelse` but never read it, so a second `feat:else` in
  one block silently flipped the branch back on instead of erroring.
- `apply_features.sh` selected files to render with a narrower pattern than the
  renderer itself matches, so a file whose first marker was written differently
  was skipped whole and shipped its markers raw.
- `bootstrap.sh`'s interactive destination defaulted to `.` — the in-place path
  that rewrites the template checkout itself. It now defaults to `../<app>`.
- `internal/common/crypto` documented a different project entirely
  (`SHIPPER_API_SECRETS_MASTER_KEY`, "per-domain Secrets ports").
- `/metrics` is in the auth middleware's public-prefix list and was documented
  nowhere; `docs/ARCHITECTURE.md` and `infra/OPERATIONS.md` now say so.
- ADR 0006 described `article`/`articlestats` packages that do not exist yet
  with status `accepted`; it is now marked not-yet-implemented.
- The `feature-matrix` "no markers left" check matched `feat:if` anywhere in a
  line, so prose documenting the marker syntax (`docs/FEATURES.md`, ADR 0001)
  would have failed CI. It now matches the renderer's own rule — line start
  only — and also rejects surviving inert `~` leaders.
- Removed `services/backend/CONTEXT.md`, a stray duplicate of the root glossary
  committed by mistake.
- `docs/ARCHITECTURE.md` omitted the `RateLimit` error code and attributed the
  code-to-status mapping to `cmd/main`; it is `e.HTTPStatus`, shared with the
  metrics middleware.
- Cache read failures in the `note` domain were discarded (`_`), so a Redis
  outage was silent on the read path while write-path failures logged. Reads now
  log the error and still fall back to the database.
- Cache hit/miss metrics moved from the `note` use cases into the Redis adapter.
  They were counted in the domain, so a build wired with `NoopCache` recorded a
  miss on every read and reported a permanent 0% hit rate for a deployment that
  has no cache at all.
- `auth.Revoker`'s doc comment described the default implementation as "an
  in-memory no-op". There is no no-op revoker: `auth/adapter/memory` is a real
  process-local denylist, and a no-op there would make logout a lie.
- CI in a fork rendered without `backend` no longer skips every job: the
  "unbootstrapped template" guard keyed on `services/backend/go.sum`, a file
  such a fork never has, so GitHub CI, GitLab CI and CodeQL short-circuited
  permanently. The guard is now gated on `backend`, CodeQL's language matrix is
  gated per app service, and the CI definitions are pruned outright when neither
  app service is selected (an empty `jobs:` is not a valid workflow).

### Changed
- Split the sample domains so each teaches one thing (ADR 0006): `note` is now
  the vertical slice and nothing else — no cache, no events — and is the domain
  a fork copies; the new `article` domain carries the cache-aside reads and the
  `article.created` publication; `notestats` becomes `articlestats`, projecting
  `article.created` into `article_stats`. `article` and `articlestats` exist to
  demonstrate Redis and RabbitMQ, so a build without either is rendered without
  them, and `note.NoopCache` / `note.NoopEvents` no longer ship: with the
  demonstrating domain pruned, no call site is left for a no-op to keep
  unguarded. `MY_PROJECT_API_NOTE_CACHE_TTL` becomes
  `MY_PROJECT_API_ARTICLE_CACHE_TTL`, and `EVENTS_NOTE_*` becomes
  `EVENTS_ARTICLE_*`. New migrations `000003_create_articles` and
  `000004_create_article_stats` replace `000003_create_note_stats`.
- `feature-matrix` CI now covers all 32 feature combinations rather than a
  curated nine. A curated subset leaves the rest to break silently, and a fork
  only finds out after it has been created.
- Consolidated feature-gated prose: `CONTRIBUTING.md` 32 marker lines to 16 and
  `CLAUDE.md` 20 to 12, by pointing at the one authoritative place instead of
  restating per-feature variants. `CLAUDE.md` no longer describes which pieces
  the build has — that is readable off `services/` and `infra/`, and cannot go
  stale there.
- Restructured the agent-facing docs so each fact has one home: `CLAUDE.md`
  drops from 179 to 77 lines, replacing its command reference (a stale-able copy
  of `make help`) and its duplicated architecture prose with pointers that state
  when to read each doc. The domain pattern, config, error codes and logging now
  live only in `docs/ARCHITECTURE.md`.
- Feature-gated the last backend-specific leftovers so a fork without `backend`
  is self-consistent: the vite dev-server `/api` proxy and `VITE_API_BASE`,
  `env/example/api.env` and `docs/` (now pruned), the Makefile help text, `.PHONY`
  lists and comments, and the backend prose in `README.md`, `CLAUDE.md` and
  `AGENTS.md` — which now describe whichever build the fork actually is.
- `CONTRIBUTING.md` and `SECURITY.md` no longer address template contributors in
  a fork: the template-maintenance framing (contribution scope, samsara
  components, "track `main` and re-apply patches") is now gated on the
  template-only pseudo-feature, and the setup/PR checklists are gated per
  feature.
- The GitHub issue templates no longer ask forks to report bugs "in the
  template".
- Frontend CI now uses `npm ci` with npm cache (was `npm install`).
