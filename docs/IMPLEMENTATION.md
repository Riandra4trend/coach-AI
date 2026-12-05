# Implementation notes

## Scope and architecture

The repository starts with the product brief and technology proposal only. The first release follows brief section 63: Google login, academy creation, teams and players, authorized document upload, extraction, Gemini embeddings, Chroma indexing, contextual Gemini conversation, validated training draft, explicit coach approval, internal scheduling, and outbound Google Calendar synchronization. Full-domain tables preserved the path to the football intelligence and curriculum work that the second release delivers: curriculum, matches and analytics modules, and a curated global coaching library.

Next.js is presentation only. A same-origin proxy forwards `/api/v1/*` and `/auth/*` to the Go API. Go owns authentication, authorization, validation, PostgreSQL access, Gemini, retrieval and integration tokens. API and River workers share packages. PostgreSQL is canonical; Chroma stores explicitly generated vectors and identifiers only. Objects live in S3-compatible storage. Missing credentials switch the feature off with a clear message to the user, never a mock response, and the startup log (`config.feature_disabled`) names the variables that would turn it on.

## Module map

| Package | Responsibility |
| --- | --- |
| `internal/config` | One validated settings struct; production refuses insecure combinations |
| `internal/store` | pgx pool plus the tenant transaction helpers that set `app.organization_id` and `app.user_id` for row-level security |
| `internal/httpx` | Bounded JSON decode with messages that name the field at fault, `Fail` (the one mapper from an error to a status and the `{error, code, request_id, field}` envelope), request ids, the access log, panic recovery, per-client rate limiting |
| `internal/apperr` | The one error type: a kind, a stable code, a user-facing message and the cause, plus the classification of PostgreSQL, context and not-found errors |
| `internal/messages` | Every sentence the API sends to a user |
| `internal/logx` | The shared slog handler: JSON or text, `LOG_LEVEL`, the service, env and version on every line, request, organization and user ids from the context, redaction and throttling |
| `internal/version` | The build version, stamped with `-ldflags` from the root `package.json` |
| `internal/health` | Liveness (`/healthz`) and readiness (`/ready`), both reporting the version |
| `internal/auth` | Google OIDC, hashed opaque sessions, CSRF and same-origin checks, role and team authorization |
| `internal/core` | Organizations, academies, teams, players, memberships, training lifecycle, feedback, resources, dashboard |
| `internal/training` | The plan schema, football validation rules and shared persistence for coach and AI drafts |
| `internal/knowledge` | Text extraction, structure-aware chunking and the durable ingestion worker |
| `internal/storage` | S3-compatible originals with type and signature validation |
| `internal/rag` | Chroma adapter, hybrid retrieval, and the PostgreSQL reauthorization every citation passes |
| `internal/ai` | Gemini access with retry and model fallback, intent classification, typed read tools, streaming orchestration, validated plan drafts; `Assistant` and `RegisterTools` let other modules use the model, budget and retrieval |
| `internal/calendar` | Internal scheduling, conflict rules, and encrypted Google Calendar export; exports `CreateEvent` so curriculum scheduling reuses the same validation, conflict and sync path |
| `internal/curriculum` | Multi-week plans and blocks, AI curriculum and session drafts, date mapping onto training days, all-or-nothing scheduling |
| `internal/matches` | Fixtures, results, player sheets, zone-tagged events, coach observations, grounded AI match reviews |
| `internal/analytics` | Team and player trends, training balance (English and Indonesian keyword classifier), weekly session-RPE, metric-cited AI insights |
| `cmd/knowledge-import` | Platform import of the curated global coaching library from `knowledge/manifest.json` |
| `internal/db` | sqlc-generated queries from `queries/*.sql` |

Next.js owns presentation only. Route handlers under `src/app/api` and `src/app/auth` proxy to
`API_INTERNAL_URL` at request time, so one built image runs in any environment and server-sent
events stream through unbuffered.

## Implementation sequence and acceptance

1. Define the schema, shared Go contracts, REST contract and pinned runtime configuration. Tenant records have organization predicates, composite foreign keys and forced RLS. Validate migrations using a real PostgreSQL instance.
2. Implement secure Google OIDC, revocable hashed sessions, CSRF, membership and team authorization, organization/team/player operations, training lifecycle and the dashboard. Validate authenticated writes, rejected cross-tenant requests and read-only roles.
3. Implement extraction, River ingestion, Gemini embeddings, Chroma adapter, authoritative hybrid retrieval and citation resolution. Validate text/heading/page preservation, Chroma explicit-vector operations, inactive-document exclusion and unsupported/OCR-required status.
4. Implement contextual Gemini orchestration, structured validated plans, conversations and source inspection. Validate malformed plans, citation invention, tool authorization and missing-configuration errors.
5. Implement coach-controlled scheduling and separate Google Calendar authorization, encrypted refresh tokens and idempotent outbound sync. Validate overlapping bookings, approval/version conflicts and duplicate prevention.
6. Implement the responsive interface against those APIs, with real loading, empty, error and configuration states. Verify the browser at desktop and mobile widths and run the first-flow Playwright suite.
7. Run Go, contract, database, Chroma, Next.js and browser checks once integrated. Live Gemini/OIDC/Calendar acceptance requires configured credentials and is reported separately from local verification.

## Design decisions

Reading the brief as a coaching workspace for academy staff: professional sports-performance language, ENERGY 1 / RHYTHM 2 / MOTION 1. Forest green identifies primary coaching actions; neutral high-contrast surfaces favor outdoor reading. System sans-serif keeps dense schedules and player lists readable without a remote font dependency. The sidebar follows the brief, displaying only working modules. Tables serve roster density; activity cards serve sequential on-field use. Status labels communicate actual lifecycle states. No invented performance data, identities, club logos or testimonials are shown. Hover/focus feedback is the only required motion. Light and dark surfaces use the same layout and accessible semantic controls.

## Risks and external acceptance

- OAuth requires Google client credentials and registered redirect URLs; no credential-free login is enabled in production.
- Gemini and embeddings require a server API key. Model IDs and embedding dimensions are explicit environment settings.
- Google Calendar access is a separate consent grant from sign-in; refresh tokens require a configured encryption key.
- Documents may contain untrusted instructions; retrieved text is data, not authority. Sources are reauthorized in PostgreSQL.
- Scanned PDFs need OCR and are surfaced as requiring OCR, not indexed as empty successes.
- Production deployment requires TLS, managed secrets, backup/restore validation and organization privacy policy. Local verification does not establish operational readiness.

Setup and verification evidence are recorded in README.md.

## Gemini tool rounds

Gemini 3 models attach a thought signature to function-call parts and reject the next round with
400 when a call is replayed without it. The chat replays the model's parts exactly as streamed
(`turnRound`), folding a signature that arrives on an empty part into the part before it. The
model that answers the first round stays for the rest of the turn, because signatures belong to
that model; if a later round fails before any text reached the coach, the turn restarts on the
next configured model.

## Audit actions added in the second release

`curriculum.created`, `curriculum.ai_generated`, `curriculum.updated`, `curriculum.approved`,
`curriculum.completed`, `curriculum.archived`, `curriculum.session_linked`,
`curriculum.session_unlinked`, `curriculum.session_released`, `curriculum.sessions_approved`, `curriculum.scheduled`;
`match.created`, `match.updated`, `match.deleted`, `match.player_stats_replaced`,
`match.event_added`, `match.event_deleted`, `match.reviewed`; `observation.created`,
`observation.deleted`; and `analytics.insights_generated`. `curriculum.session_released` is written on the
old curriculum when linking frees a session that a completed or archived curriculum held.
`curriculum.sessions_approved` records one "Approve all sessions" request; each session in it also gets
its own `training.approved`, as a single approval does.
