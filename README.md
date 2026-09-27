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
  younger. "Draft session" turns an outline into a normal training draft that still needs approval.
  Scheduling previews each linked session on the team's training days in the academy's time zone,
  skipping match days and the dates you exclude. On the planning board the coach drags sessions to
  other days inside their block (or places them by click and keyboard); confirming re-checks
  everything and creates every event or none.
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
`GEMINI_LIGHT_MODEL` first. For reliable daily use, enable billing on the Google AI Studio project.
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
TypeScript client types with `npm run generate:api`.

## Run it with Docker

```bash
cp .env.example .env          # then fill in the values below
docker compose up -d --build  # postgres, chroma, minio, migrate, api, worker, web
open http://localhost:3000
```

`migrate` runs first: it creates the `coach_app` role, applies the SQL migrations and the River job
tables, then grants the application role access. The API refuses to start as a superuser or as a
role with `BYPASSRLS`.

## Run it without Docker

```bash
docker compose up -d postgres chroma minio           # dependencies only
cd services/api
export $(grep -v '^#' ../../.env | xargs)            # or export the variables yourself
go run ./cmd/migrate                                 # schema + job tables
go run ./cmd/api                                     # http://127.0.0.1:8080
go run ./cmd/worker                                  # ingestion and calendar export
cd ../../apps/web && npm install && npm run dev      # http://localhost:3000
```

PDF extraction shells out to Poppler's `pdftotext`. Install it locally with
`brew install poppler` or `apt-get install poppler-utils`; the API image already contains it.

### Sample data

```bash
cd services/api
go run ./cmd/seed -email you@example.com -name "Your Name"
```

Creates an academy with three teams, squads, equipment, a facility and coach observations, plus
enough history for every screen: five recorded matches per team with player sheets and an upcoming
fixture, five weeks of completed training with feedback, RPE and per-player attendance, the coming
week on the calendar, an approved session to schedule, a completed curriculum (U14) and a draft one
to approve and schedule (U12). Each run adds a new sample academy to the account, so switch to it in
the organization picker. Every record is labelled as sample data, and the command refuses to run
when `APP_ENV=production`.

## Configuration

`.env.example` documents every variable. The ones that decide what actually works:

| Variable | Effect when missing |
| --- | --- |
| `DATABASE_URL` | The API does not start |
| `GOOGLE_CLIENT_ID` / `GOOGLE_CLIENT_SECRET` | Sign-in screen says Google login is unconfigured; Calendar cannot be connected |
| `GEMINI_API_KEY` | Chat returns an actionable 503 and document indexing is disabled; everything else works |
| `CHROMA_URL` | Retrieval falls back to PostgreSQL full-text search; indexing reports the failure |
| `S3_*` | Uploads are rejected with an explanation |
| `TOKEN_ENCRYPTION_KEY` | Google Calendar stays unconfigured, because refresh tokens would be unencrypted |
| `DEV_AUTH=true` (development only) | Enables a clearly labelled local sign-in for testing |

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
docker compose run --rm knowledge -scan                           # catalogue new files into manifest.json
docker compose run --rm knowledge -actor-email you@example.com    # upload and queue indexing
```

The worker then extracts, embeds and indexes each document into the global library (readable by
every academy, citable by the assistant and the curriculum generator). Embedding runs one batch at
a time and waits out Gemini's per-minute limit, so a large library takes a while on a free-tier
key; progress shows on the Knowledge page. The same importer also runs without Docker:

```bash
cd services/api
export $(grep -v '^#' ../../.env | xargs)
export DATABASE_URL="postgres://coach_app:$APP_DB_PASSWORD@127.0.0.1:55432/coach?sslmode=disable"
go run ./cmd/knowledge-import -actor-email you@example.com -dry-run   # validate first
go run ./cmd/knowledge-import -actor-email you@example.com            # upload and queue indexing
go run ./cmd/knowledge-import -actor-email you@example.com -fetch     # re-download missing originals
```

Details, the legitimacy policy and how to add a document: [knowledge/README.md](knowledge/README.md).

## Tests

```bash
cd services/api && go test ./...                 # domain, validation, policy, chunking
cd apps/web && npx tsc --noEmit && npm run build  # strict TypeScript and production build
cd apps/web && npm run test:e2e                   # Playwright against a running stack
```

The Playwright suite drives the real API: sign in, create an academy and team, add a player, build a
plan, approve it, schedule it, and see it on the calendar. It needs `DEV_AUTH=true` and a running
web and API.

Chroma contract tests run only when `CHROMA_URL` points at a live server:

```bash
CHROMA_URL=http://127.0.0.1:8000 go test ./internal/rag/ -run Chroma -v
```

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
