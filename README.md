# Football Coach AI

A coaching workspace for football academies. It keeps a club's teams, players, training plans,
schedule and coaching documents in one place, and adds an assistant that answers from those
records rather than from generic drill lists.

The assistant drafts and analyses. It never schedules, edits or deletes anything: a coach
approves a plan, and a coach puts it in the calendar.

## What this release does

| Area | Status |
| --- | --- |
| Google sign-in, server sessions, CSRF, organization and team authorization | Implemented |
| Organizations, academies, teams, players, memberships, equipment, facilities | Implemented |
| Training plans: draft, validate, edit, approve, schedule, feedback | Implemented |
| Internal calendar with conflict rejection and optimistic versioning | Implemented |
| Knowledge base: upload, extract, chunk, embed, index, search, cite, re-index, delete | Implemented |
| Gemini assistant: intent classification, typed read tools, streaming answers, validated plan drafts, retry and model fallback | Implemented |
| Google Calendar export, including reconnect and disconnect | Implemented |
| Curriculum: multi-week plans (2–12 weeks, half or full season), AI drafts grounded in the knowledge library, block sessions, schedule preview and all-or-nothing confirm | Implemented |
| Matches: fixtures and results, team and player statistics, zone-tagged events, coach observations, grounded AI match reviews | Implemented |
| Analytics: results and trends, training balance by theme, weekly session-RPE load, attendance, player pages, metric-cited AI insights | Implemented |
| Global coaching library: official federation and open-access publications imported with `knowledge-import` | Implemented |
| Google Classroom; writing player assessments, development goals and per-player attendance | Not in this release |

### Curriculum, matches and analytics

- **Curriculum.** A curriculum is a DRAFT until a coach with `training:approve` approves the exact
  version on screen; only one ACTIVE curriculum per team may cover a date. AI drafts set every date
  on the server, cite only sources they were given, and cap HIGH load to MEDIUM for U10 and
  younger. "Draft session" turns an outline into a normal training draft that still needs approval;
  "Draft all sessions" drafts every empty outline one after another and stops at the first error, so
  a spent Gemini quota does not waste further requests. "Approve all sessions" approves the listed
  drafts in one request at the versions on screen, all or nothing, without a model call. Scheduling
  is a planner: approved sessions on the left, the curriculum's weeks on the right. The coach drags
  each session onto a day (or selects it and picks a day), or lets auto-place use the team's
  training days, skipping match days and excluded dates; confirming re-checks everything and creates
  every event or none.
- **Matches.** Writes need `match:write` (owner, academy admin, technical director, head coach,
  assistant coach, analyst). Events can be tagged from kick-off (15-minute allowance) or on a
  completed match, on a 3×3 pitch grid. `PUT /player-stats` replaces the whole sheet and requires
  `items` (`[]` clears it). AI reviews use only stored data and report data gaps instead of
  inventing patterns.
- **Analytics.** Everything is computed from stored records and reports its sample size. Training
  themes are classified from session titles and objectives with an English and Indonesian keyword
  map (`GET /analytics/themes`). Development-domain distribution counts only ACTIVE or COMPLETED
  curricula; unreviewed AI drafts are excluded. AI insights must reference metrics that exist.

The assistant can read all three through chat tools (`get_active_curriculum`, `get_match_detail`,
`get_match_event_summary`, `get_player_match_stats`, `get_team_performance_trend`,
`get_attendance_summary`, `get_training_load_trend`, `get_training_balance`, `get_player_trend`).

### Gemini quotas

Every coach message uses 3–5 Gemini requests (classification, tool rounds, and a plan draft when
asked). A free-tier API key is limited per model per day (20 requests for `gemini-3.5-flash` at
the time of writing) and is the first to receive `503 high demand`. The API therefore retries once
and then moves through `GEMINI_FALLBACK_MODELS`; intent classification runs on
`GEMINI_LIGHT_MODEL` first. Document indexing cannot switch models, because the vectors must match
the index. The worker therefore stores each document's chunks first, so a new document answers
keyword searches at once (status `KEYWORD_ONLY`), and adds the vectors afterwards. It indexes one
document at a time (its own `knowledge` queue) and waits out per-minute quota errors on each embedding
batch; when the free tier's daily embedding limit (about 1,000 chunks) is used up, the job sleeps
until the quota resets at midnight Pacific time. The global library has about 2,900 chunks, so on a
free-tier key its vectors take about three days. For reliable daily use, enable billing on the Google
AI Studio project.
Failures are logged with the model, round and the upstream error (`docker compose logs api`).

## Architecture

```
Browser ──► Next.js (UI only, proxies /api and /auth) ──► Go API ──► PostgreSQL (authoritative)
                                                            ├──► ChromaDB (vectors only)
                                                            ├──► Gemini (reasoning, embeddings)
                                                            └──► S3 storage (original files)
                                                   Go worker ──► ingestion, indexing, calendar export
```

Go owns domain logic, authorization and every database access. PostgreSQL is authoritative for
documents, chunk text and citations; Chroma only proposes chunk identifiers, and every identifier
is re-checked in PostgreSQL before its text reaches the model or the coach.

Details: [docs/IMPLEMENTATION.md](docs/IMPLEMENTATION.md), [TECH_STACK.md](TECH_STACK.md), and the API
contract in [packages/contracts/openapi.yaml](packages/contracts/openapi.yaml). Regenerate the
TypeScript client types with `make generate-api`.

In production the web runs on Cloudflare Workers at `coach.weaveward.com`, and the API, worker and
Chroma run on a DigitalOcean host behind a Cloudflare Tunnel at `coach-api.weaveward.com`:
[docs/operations/deployment.md](docs/operations/deployment.md).

## Run it with Docker

```bash
cp .env.example .env          # then fill in the values below
make up                       # postgres, chroma, minio, migrate, api, worker, web
make seed EMAIL=you@example.com   # optional: a complete sample academy
open http://localhost:3000
```

`make up` is `docker compose up -d --build` with the build stamped with the root `package.json`
version; the plain compose commands below work too and stamp `dev`.

`migrate` runs first: it creates the `coach_app` role, applies the SQL migrations and the River job
tables, then grants the application role access. The API refuses to start as a superuser or as a
role with `BYPASSRLS`.

The `seed` and `knowledge-import` services belong to the `tools` profile: `docker compose run` starts
them on demand, so neither needs a local Go toolchain. [docs/GETTING_STARTED.md](docs/GETTING_STARTED.md)
walks through setup, the sample accounts and loading the knowledge libraries step by step.

## Run it without Docker

```bash
make services                 # postgres, chroma and minio only
make install                  # Go modules and the web dependencies
make migrate                  # schema + job tables
make api                      # http://127.0.0.1:8080
make worker                   # ingestion and calendar export
make web                      # http://localhost:3000
```

`make migrate`, `make api` and `make worker` read `.env` first. Without `make`, export the
variables from `.env` yourself and run `go -C services/api run ./cmd/api` (and `./cmd/migrate`,
`./cmd/worker`), and `npm --prefix apps/web run dev`.

PDF extraction shells out to Poppler's `pdftotext`. Install it locally with
`brew install poppler` or `apt-get install poppler-utils`; the API image already contains it.

### Sample data

```bash
docker compose run --rm seed -email you@example.com -name "Your Name"
# or, with Go installed and .env exported: go -C services/api run ./cmd/seed -email you@example.com
```

Creates a complete academy dated around the day it runs: five teams (U8 to U16) with 80 players,
ten staff and family accounts covering every role, 15 weeks of training in every lifecycle state
with feedback and per-player attendance, upcoming sessions, curricula (completed, active, draft and
archived), fixtures and results with player sheets and zone-tagged events, coach observations,
assessments, development goals, calendar events of every type, and eleven academy documents queued
for indexing. Every record is labelled as sample data; the few records that stand in for model
output say they were written by the seed, not by Gemini. The command refuses to run when
`APP_ENV=production` and does nothing on a second run for the same email (`-force` adds another
copy). After adding `GEMINI_API_KEY`, `-retry-documents` queues the academy documents for indexing
again. Sign-in details and a guided tour: [docs/GETTING_STARTED.md](docs/GETTING_STARTED.md).

## Configuration

`.env.example` documents every variable. The ones that decide what actually works:

| Variable | Effect when missing |
| --- | --- |
| `DATABASE_URL` | The API does not start |
| `GOOGLE_CLIENT_ID` / `GOOGLE_CLIENT_SECRET` | Sign-in screen says Google login is unconfigured; Calendar cannot be connected |
| `GEMINI_API_KEY` | Chat returns an actionable 503, and documents are indexed for keyword search only (`KEYWORD_ONLY`); everything else works |
| `CHROMA_URL` | Retrieval falls back to PostgreSQL full-text search; indexing reports the failure |
| `CHROMA_HOST_PORT` | Compose publishes Chroma on host port 8000; set another port when 8000 is taken |
| `S3_*` | Uploads are rejected with an explanation |
| `TOKEN_ENCRYPTION_KEY` | Google Calendar stays unconfigured, because refresh tokens would be unencrypted |
| `DEV_AUTH=true` (development only) | Enables a clearly labelled local sign-in for testing |
| `LOG_LEVEL`, `LOG_FORMAT` | `debug` and readable text in development, `info` and JSON lines in production ([docs/operations/logging.md](docs/operations/logging.md)) |

A feature left off by a missing setting is named, with the variables it needs, in the startup log
rather than in what users see. Production values start from `.env.production.example`, and
[docs/operations/deployment.md](docs/operations/deployment.md#environment-variables) lists every
variable.

Google OAuth redirect URIs to register: `PUBLIC_URL/auth/google/callback` and
`PUBLIC_URL/auth/google-calendar/callback`.

Changing `EMBEDDING_DIMENSIONS` or `GEMINI_EMBEDDING_MODEL` invalidates existing vectors: set a new
`INDEX_VERSION` and re-index the documents, which writes into a fresh collection.

## Global coaching library

`knowledge/` holds a curated library of official coaching publications (FIFA, UEFA, national
federations including PSSI, and open-access sports-science consensus statements) covering every
age group. `knowledge/manifest.json` records each document's publisher, source URL, checksum, age
groups and topics; the originals under `knowledge/library/` are git-ignored because they are
third-party copyrighted works kept for internal reference only. To add documents, copy them into `knowledge/library/<publisher>/` (PDF, DOCX, HTML,
TXT or MD) and run, with the stack up:

```bash
docker compose run --rm knowledge-import -scan                           # catalogue new files into manifest.json
docker compose run --rm knowledge-import -actor-email you@example.com    # upload and queue indexing
```

The worker then extracts, embeds and indexes each document into the global library (readable by
every academy, citable by the assistant and the curriculum generator). Embedding runs one batch at
a time and waits out Gemini's per-minute limit, so a large library takes a while on a free-tier
key; progress shows on the Knowledge page. The same importer also runs without Docker:

```bash
docker compose run --rm knowledge-import -actor-email you@example.com -dry-run   # validate first
docker compose run --rm knowledge-import -actor-email you@example.com            # upload and queue indexing
```

Or from a Go toolchain on the host:

```bash
export $(grep -v '^#' .env | xargs)
export DATABASE_URL="postgres://coach_app:$APP_DB_PASSWORD@127.0.0.1:55432/coach?sslmode=disable"
go -C services/api run ./cmd/knowledge-import -actor-email you@example.com -dry-run   # validate first
go -C services/api run ./cmd/knowledge-import -actor-email you@example.com            # upload and queue indexing
go -C services/api run ./cmd/knowledge-import -actor-email you@example.com -fetch     # re-download missing originals
```

Details, the legitimacy policy and how to add a document: [knowledge/README.md](knowledge/README.md).

## Tests

```bash
make fmt-check vet test       # gofmt, go vet, then domain, validation, policy and chunking tests
make typecheck build-web      # strict TypeScript and the production Next.js build
make e2e                      # Playwright against a running stack
make ci                       # everything CI runs
```

The Playwright suite drives the real API: sign in, create an academy and team, add a player, build a
plan, approve it, schedule it, and see it on the calendar. It needs `DEV_AUTH=true` and a running
web and API.

Chroma contract tests run only when `CHROMA_URL` points at a live server:

```bash
CHROMA_URL=http://127.0.0.1:8000 go -C services/api test ./internal/rag/ -run Chroma -v
```

## Commands

Every command goes through `make`, and `make help` lists every target with a one-line description.
Nothing changes into a package directory: Go commands run as `go -C services/api ...` and web
commands as `npm --prefix apps/web ...`, which is also what to type on a machine without `make`.

```bash
make help                     # every target
make install                  # Go modules and the web dependencies
make up | stop | down | logs  # the Docker stack
make services                 # postgres, chroma and minio only, for host processes
make migrate | api | worker | web   # host processes, reading .env
make fmt-check | vet | test | typecheck | lint | build   # quality gates
make generate-api             # regenerate the web's OpenAPI types
make hooks                    # install the lefthook pre-push hooks
make prod-config | prod-migrate | prod-up | prod-logs   # the production host
```

## Version and health

The root `package.json` version is the single version of the whole repository, and **every change
bumps it** in the same commit: patch for a fix, chore or docs change, minor for a feature, major for
a breaking change. `make version` prints it. The Makefile passes it as `APP_VERSION` to both image
builds, which stamp it into the Go binaries and the web build, and the health endpoints serve it,
so a deployed build names itself:

| Endpoint | Answers |
| --- | --- |
| `GET /healthz` on the API | `{"status":"ok","version":...}`: liveness only, nothing is probed |
| `GET /ready` on the API | `{"status","version","dependencies"}`, and **503** when PostgreSQL does not answer |
| `GET /health` on the web | `{"status":"ok","version":...}`: the web's own version, without calling the API |

Both versions differing means the web and the API are deployed out of step.

## Operations

| Document | Answers |
| --- | --- |
| [docs/operations/deployment.md](docs/operations/deployment.md) | How the web reaches Cloudflare Workers and the API a DigitalOcean host behind a Cloudflare Tunnel, every environment variable, and the timeouts to plan around |
| [docs/operations/logging.md](docs/operations/logging.md) | Where logs go, what every line carries, and what is redacted first |

## Contributing

[AGENTS.md](AGENTS.md) holds the rules for people and agents alike. Pull requests fill in
`.github/PULL_REQUEST_TEMPLATE.md` and reviews follow `.github/PULL_REQUEST_REVIEW_TEMPLATE.md`.
Branch off `main`, keep the branch short-lived, and squash-merge once CI is green. CI runs `gofmt`,
`go vet` and `go test` for the API and a typecheck and production build for the web on every pull request;
`make hooks` installs a pre-push hook that runs `go vet`, `go test` and the web typecheck first.

## Verified, and not yet verified

Verified locally against real PostgreSQL 18 and ChromaDB 1.3, with the Gemini HTTP API replaced by a
local contract double (`GEMINI_BASE_URL`): sign-in and sessions, tenant isolation, CSRF, the full
training lifecycle, calendar conflicts, document ingestion through to hybrid retrieval and citation,
the streaming assistant with tool calls, and rejection of invalid model output.

Not verified here, because it needs your credentials: live Gemini responses, Google sign-in, and
Google Calendar export. Configure the keys and run the flows in the UI; every one of those paths
reports its own failure state rather than pretending to succeed.

## Security notes

Sessions are opaque tokens stored as hashes, with CSRF tokens and same-origin checks on writes.
Every tenant table carries `organization_id` with composite foreign keys and forced row-level
security, and the application connects with a role that cannot bypass it. Google refresh tokens are
encrypted with AES-GCM bound to the organization and user. Retrieved document text and tool results
are treated as data, never as instructions.
