# Football Coach AI — technology stack

Architecture proposal, updated 22 September 2026. This document specifies the intended implementation; it does not claim that the application is already built.

Use **Next.js + Go + PostgreSQL + ChromaDB + Google Gemini**. PostgreSQL is the relational SQL database and authoritative store for application data. ChromaDB is the vector search service for coaching knowledge.

## Selected technologies

| Layer | Choice | Responsibility |
| --- | --- | --- |
| Web application | Next.js App Router, React, TypeScript strict mode | Dashboard, AI chat, teams, players, training, curriculum, calendar, knowledge administration |
| Styling and components | Tailwind CSS, shadcn/ui, Lucide icons | Accessible, responsive coaching interface |
| Client data and forms | TanStack Query, React Hook Form, Zod | Interactive API state, forms, and client validation |
| API | Go, `net/http`, chi | REST endpoints, streaming chat, business rules, authorization |
| API contract | OpenAPI, generated TypeScript client | Consistent request/response types across Go and Next.js |
| Relational database | PostgreSQL | Organizations, users, permissions, teams, players, matches, training, calendar, conversations, citations, job state |
| Database access | sqlc + pgx | Typed Go queries generated from reviewed SQL |
| Database migrations | Goose SQL migrations | One versioned schema owned by the Go service |
| Vector search | ChromaDB in server mode | Embeddings and retrieval metadata for global and organization knowledge |
| AI | Google Gemini through the Google GenAI Go SDK | Intent classification, coaching reasoning, structured training plans, tool calls |
| Embeddings | Gemini embedding model, configured separately | Document and query vectors with a consistent model, dimension, and preprocessing policy |
| Authentication | Google OpenID Connect in Go | Identity verification and server-managed sessions |
| Authorization | Go permission policies + PostgreSQL row-level security | Organization, team assignment, player, and parent access boundaries |
| Background jobs | River with PostgreSQL | Ingestion, embedding, indexing, calendar sync, reminders, retries |
| Upload storage | S3-compatible object storage | Original PDFs, DOCX files, images, and exports |
| Text extraction | Go worker with Poppler `pdftotext`, DOCX XML parsing, and text/HTML parsers | Page-aware extraction before chunking; OCR can be added for scanned documents |
| Calendar | Internal PostgreSQL calendar + Google Calendar API | Canonical schedule, approved synchronization, recurrence and conflict handling |
| Optional learning integration | Google Classroom API | Coach-approved materials and assignments |
| Deployment | Docker Compose for development; containers and managed PostgreSQL/object storage in production | Separate web, API, worker, and persistent Chroma services |
| Observability | Go `slog`, OpenTelemetry, error tracking | Request traces, job failures, AI usage, retrieval diagnostics, audited tool actions |
| Tests | Go tests, integration tests against PostgreSQL/Chroma, Playwright | Tenant isolation, RAG, validated AI outputs, scheduling, and end-to-end coaching flow |

Use supported stable releases and pin exact dependency versions and container digests during implementation. Do not depend on floating production image tags. Next.js currently documents the App Router and TypeScript/Tailwind setup in its [installation guide](https://nextjs.org/docs/app/getting-started/installation).

## Service boundaries

```mermaid
flowchart TD
    Browser[Coach's browser] --> Edge[HTTPS gateway]
    Edge -->|Pages and assets| Web[Next.js web]
    Edge -->|/api/v1 and /auth| API[Go API]
    Web -->|Server rendering with user session| API
    API --> PG[(PostgreSQL)]
    API --> Chroma[(ChromaDB)]
    API --> Gemini[Google Gemini]
    API --> Storage[Object storage]
    PG --> Worker[Go background worker]
    Worker --> PG
    Worker --> Chroma
    Worker --> Gemini
    Worker --> Storage
    Worker --> Calendar[Google Calendar]
```

Go owns domain operations and all database access. Next.js renders the interface and calls the Go API; server actions may be thin API clients. The browser never connects directly to PostgreSQL, ChromaDB, or Gemini. Expose the frontend and API on the same origin to simplify secure session cookies and streaming.

Start with a modular Go service and a worker built from the same codebase. Separate processes allow ingestion and synchronization to run independently from interactive requests. A Python application backend is unnecessary for this design.

The [chi router](https://github.com/go-chi/chi) uses standard Go HTTP handlers. [sqlc](https://docs.sqlc.dev/en/latest/howto/generate.html) generates Go query code with pgx support. [River](https://riverqueue.com/docs) supplies the PostgreSQL-backed Go job queue, so Redis is optional for a later caching or distributed rate-limiting requirement.

## PostgreSQL and ChromaDB responsibilities

| PostgreSQL: authoritative records | ChromaDB: derived retrieval index |
| --- | --- |
| Organizations, academies, memberships, role permissions | Coaching-document embeddings |
| Teams, rosters, players, historical assessments | Chunk IDs and document/version IDs |
| Matches, statistics, coach observations | Organization/scope, age-group, topic and language filters |
| Training plans, activities, attendance, feedback | Embedding model and index-version metadata |
| Curricula, facilities, equipment, calendar events | Semantic similarity search results |
| Document registry, chunk text, citation metadata, full-text index | Optional semantic index of authorized coach notes |
| Conversations, approvals, audits, integrations, jobs | Rebuildable data, never the sole copy of an uploaded document |

Choose PostgreSQL rather than leaving the database unspecified as “SQL.” This design uses its relational constraints, transactions, JSONB, full-text search, and row-level security. pgvector is not needed because the requested vector store is ChromaDB.

Keep document text and citation records in PostgreSQL even when an index also stores text in Chroma. This provides keyword search, authoritative access checks, and a way to rebuild the vector index. Keep original files in object storage.

## Authentication and tenant authorization

Go completes Google OpenID Connect and creates an opaque session whose token hash is stored in PostgreSQL. Use secure HttpOnly cookies, session expiry/revocation, OAuth state and nonce checks, ID-token verification, and CSRF protection for state-changing requests. Google identity uses the verified issuer/subject pair, not a client-provided email address. The [Google OIDC guide](https://developers.google.com/identity/openid-connect/openid-connect) describes the server flow.

The active organization is a selection checked against current membership. Request parameters, prompts, model tool arguments, and Chroma metadata cannot grant organization membership. Resolve permissions server-side on every operation, including streamed requests and source downloads.

Use organization roles, configurable role-permission mappings, coach-team assignments, player-user links, and parent-player links. Organization membership alone does not give a parent access to every player. Background jobs carry an organization identifier and revalidate the authority relevant to their action.

Every tenant-owned SQL table carries `organization_id`. Use composite foreign keys such as `(organization_id, team_id)` so related records cannot belong to different organizations. Apply organization predicates in generated queries and transaction-local tenant context for RLS. Use a non-owner application database role without `BYPASSRLS`, and apply `FORCE ROW LEVEL SECURITY` where appropriate. PostgreSQL documents owner and privileged-role exceptions in its [row security guide](https://www.postgresql.org/docs/current/ddl-rowsecurity.html).

Keep Chroma on a private network behind service authentication appropriate to the deployment. Map each organization to its own knowledge collection, plus a separate global collection whose writes require platform administration. The backend chooses collection IDs from trusted configuration and membership; the browser and model cannot choose them. Recheck returned chunk IDs against PostgreSQL authorization and active document versions before including any text in a prompt or response. Collections are a logical partition, not a substitute for authorization.

Chroma supports a [separate server process](https://docs.trychroma.com/docs/run-chroma/client-server). Use a narrow Go adapter for the pinned server's HTTP API, or a reviewed compatible client. Contract-test collection management, explicit-vector upserts, search, filters, and deletion against that exact server version. Do not assume a community Go client is an official Chroma SDK.

## Knowledge ingestion and retrieval

Ingestion:

1. Authorize the upload; validate file type and size; store the original file and a document version record.
2. Enqueue a durable ingestion job in the same PostgreSQL transaction as the document state change.
3. Extract text with headings, paragraph boundaries, page numbers, and source metadata. Mark scanned PDFs as requiring OCR if text extraction is empty.
4. Chunk along document structure, targeting approximately 500–1,200 tokens with bounded overlap. Enforce the configured embedding model's input limit.
5. Save chunks and citation metadata in PostgreSQL. Embed each chunk using the configured Gemini model and explicit retrieval preprocessing.
6. Upsert deterministic chunk IDs and explicit vectors into the authorized Chroma collection. Disable implicit/default embedding generation.
7. Publish the indexed document version only after all expected vectors are present. Retry failures idempotently and expose processing status in the UI.

Google supports embedding generation from Go; model input handling and normalization requirements differ between embedding models. Preserve the embedding model, output dimensions, and preprocessing version as index configuration, and rebuild into a new index version when they change. See [Gemini embeddings](https://ai.google.dev/gemini-api/docs/embeddings).

Retrieval:

1. Determine permitted organization, team, and player context.
2. Retrieve team facts with reviewed SQL tools according to the classified intent.
3. Embed the coaching-knowledge query with the matching embedding configuration.
4. Search the organization's collection and the global collection independently, applying relevant age-group/topic/language filters.
5. Run PostgreSQL full-text search over authorized active chunks when useful; use a language configuration appropriate to English and Indonesian content.
6. Reauthorize all candidate chunk IDs in PostgreSQL, including document, team, and player access rules; resolve authorized excerpts and source locations before sending text to any external reranker, cache, or model.
7. Combine authorized candidate rankings, for example with reciprocal rank fusion. Deduplicate, optionally rerank, cap the final context budget, and recheck document visibility and active versions before constructing Gemini context. Scope retrieval caches to the organization, access policy, and index version.
8. Validate citations against retrieved IDs. Return an insufficient-evidence state when retrieval does not support the answer.

PostgreSQL and Chroma updates cannot share one atomic transaction. Use job/outbox state, deterministic IDs, version activation, tombstones, and reconciliation for retries, reindexing, and deletion. Immediately exclude deleted or unauthorized chunks through PostgreSQL checks even while asynchronous vector cleanup is pending.

## AI orchestration and approved actions

Implement separate Go packages for intent classification, context building, RAG, Gemini access, output validation, tool dispatch, approval checks, and audit logging. Persist structured team facts in domain tables; conversation summaries are only conversational memory.

Use the Google GenAI Go SDK for supported Gemini operations. Select reasoning and embedding model IDs through environment configuration and validate required capabilities at startup. Gemini supports JSON Schema output; application validation must still check football-specific constraints. See [structured output documentation](https://ai.google.dev/gemini-api/docs/structured-output).

Tools have typed parameters, a permission policy, an execution category, an audit record, and a bounded result. The model never receives database credentials or executes arbitrary SQL. Tool results and retrieved documents are untrusted content and cannot override application policies.

Read and draft operations can execute immediately. Scheduling must have explicit user intent; deletion must have explicit confirmation. Bind approvals to the exact actor, organization, tool, arguments, resource version, and expiry. Revalidate access and conflicts at execution, and use idempotency keys to prevent duplicate writes after retries.

Validate generated training plans in Go against JSON Schema and domain rules: positive activity durations, total duration matching the session, sensible player counts, equipment quantities, permitted training-load values, and references to actual retrieved records. Zod validates browser forms and API payloads at the UI boundary; it is not the backend security boundary.

Store generation usage, selected context IDs, source IDs, tool arguments/results with sensitive-field redaction, and a concise user-facing recommendation explanation. Do not store hidden reasoning traces as a product feature.

## Calendar and Google integration

PostgreSQL holds the internal calendar and named IANA time zones. Store timestamps with time zone, recurrence rules and exceptions, resource bookings, version numbers, and links to training sessions or matches. Enforce booking conflicts transactionally so concurrent scheduling requests cannot bypass a UI preview.

Use a separate Google authorization grant for Calendar access and request the minimum scopes for the selected synchronization mode. Encrypt refresh tokens server-side. Signing in with Google is separate from authorizing Calendar or Classroom access.

The first vertical slice implements internal scheduling and platform-to-Google export. Persist a unique mapping between the internal event and the connected Google calendar/event. Enqueue changes transactionally, retry idempotently, and show sync failures with a reconnect action.

Later enable inbound and two-way synchronization with incremental sync tokens, deletion handling, conflict resolution, and expiring notification-channel renewal. An invalid sync token requires a full resync; see [Google's synchronization guide](https://developers.google.com/workspace/calendar/api/guides/sync).

## Intended repository structure

```text
coach-AI/
  apps/
    web/
      src/app/                 # Next.js routes and layouts
      src/components/          # Shared UI and domain components
      src/features/            # Chat, teams, players, training, calendar
      src/lib/api/             # Generated client and session-aware calls
  services/
    api/
      cmd/api/                 # HTTP server
      cmd/worker/              # Durable background jobs
      internal/
        auth/ organizations/ teams/ players/
        training/ curriculum/ matches/ calendar/
        ai/ rag/ knowledge/ integrations/ analytics/
        jobs/ storage/ observability/
        db/                    # Generated sqlc code
      migrations/              # Goose SQL schema migrations
      queries/                 # SQL query sources
      sqlc.yaml
      go.mod
  packages/contracts/
    openapi.yaml
    schemas/                   # Training and tool JSON Schemas
  infrastructure/
    docker/
  docs/
  compose.yaml
  .env.example
```

## Data model outline

The detailed schema should retain the football fields in the product brief and add the ownership and lifecycle entities below. Distinguish organizations from academy/club units when one organization operates several academies.

| Domain | Tables |
| --- | --- |
| Identity and permissions | users, identities, sessions, organizations, academies, memberships, roles, permissions, role_permissions, membership_roles, coach_team_assignments, player_user_links, parent_player_links |
| Team and player data | teams, team_rosters, players, player_assessments, player_development_goals, availability, coach_observations |
| Match data | matches, player_match_stats, match_events |
| Training | training_sessions, training_activities, training_equipment, training_attendance, training_feedback, training_source_references |
| Curriculum | curricula, curriculum_blocks, curriculum_session_templates |
| Scheduling and resources | calendar_events, calendar_recurrence_exceptions, event_participants, facilities, resource_bookings, equipment_inventory |
| Knowledge | knowledge_documents, document_versions, document_chunks, knowledge_collections, index_jobs |
| AI and audit | conversations, messages, tool_calls, tool_results, action_approvals, referenced_entities, referenced_chunks, ai_usage, audit_logs |
| Integrations and delivery | oauth_connections, calendar_connections, calendar_event_mappings, sync_cursors, notifications, outbox_events, River-managed job tables |

Training origin (`AI_GENERATED` or `COACH_CREATED`) is separate from lifecycle status (`DRAFT`, `APPROVED`, `SCHEDULED`, `COMPLETED`, `CANCELLED`, `ARCHIVED`). Historical player assessments and actual training feedback must remain appendable over time. Use relational columns for commonly queried fields and JSONB for validated extension metrics.

## Initial API surface

All organization routes validate both membership and resource-level permission; path identifiers alone are not authorization.

```text
GET    /auth/google/start
GET    /auth/google/callback
POST   /auth/logout
GET    /api/v1/me
POST   /api/v1/organizations
GET    /api/v1/organizations/{org}/teams
POST   /api/v1/organizations/{org}/teams
GET    /api/v1/organizations/{org}/teams/{team}/players
POST   /api/v1/organizations/{org}/teams/{team}/players
POST   /api/v1/organizations/{org}/knowledge/documents
GET    /api/v1/organizations/{org}/knowledge/documents/{document}
POST   /api/v1/organizations/{org}/knowledge/search
POST   /api/v1/organizations/{org}/conversations
POST   /api/v1/organizations/{org}/conversations/{conversation}/messages
POST   /api/v1/organizations/{org}/training/drafts
PATCH  /api/v1/organizations/{org}/training/{session}
POST   /api/v1/organizations/{org}/actions/{action}/approve
GET    /api/v1/organizations/{org}/calendar/events
POST   /api/v1/organizations/{org}/calendar/events
PATCH  /api/v1/organizations/{org}/calendar/events/{event}
DELETE /api/v1/organizations/{org}/calendar/events/{event}
POST   /api/v1/organizations/{org}/integrations/google-calendar/connect
POST   /api/v1/organizations/{org}/integrations/google-calendar/sync
```

Stream chat using an authenticated streaming HTTP response with structured events for context, text, proposals, approval requests, completion, and recoverable errors. Enforce deadlines, cancellation, pagination, upload limits, request validation, and per-organization AI budgets.

## Implementation order and acceptance

1. Foundation: login, organization creation, permissions, teams, players, dashboard, training storage, internal calendar.
2. First complete flow: authorized PDF upload → extraction → Gemini embeddings → Chroma indexing → contextual Gemini chat → validated training draft → coach save/approval → internal event → Google Calendar export.
3. Football intelligence: match statistics, historical assessments, observations, attendance, feedback, and safe analytical query tools.
4. Curriculum: blocks, generators, schedule preview, facility checks, and adaptive recommendations.
5. Integrations and analytics: two-way calendar sync, optional Classroom, notifications, trends, and proactive evidence-linked insights.

Validate tenant isolation across both stores, authorization for parent/player roles, citation accuracy, chunking behavior, malformed model output, approval replay, calendar races, index deletion/reindex retries, and duplicate calendar-sync prevention. The first flow is complete only when tested with actual PostgreSQL, Chroma, Gemini, Google login, and Google Calendar credentials; test doubles may supplement those integration checks but cannot establish that live integrations work.

## Changes to the original brief

Replace the backend alternatives with Go; Prisma/SQLAlchemy with sqlc + pgx and SQL migrations; all pgvector ingestion/retrieval/configuration references with ChromaDB; and Redis + BullMQ with River as the initial job system. Move AI orchestration, authentication, authorization, integrations, and database ownership into Go. Keep Next.js for presentation and API consumption. Preserve the original product modules, football domain requirements, coaching approval workflow, and distinction between coaching knowledge and team facts.
