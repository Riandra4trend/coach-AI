# Deployment

Production runs in two places. The Next.js web runs on Cloudflare Workers at `coach.weaveward.com`. The Go API, the River worker and Chroma run on one DigitalOcean host that is reached only through a Cloudflare Tunnel at `coach-api.weaveward.com`. PostgreSQL is a DigitalOcean managed database, and uploaded originals live in Cloudflare R2 (or DigitalOcean Spaces).

```
Browser ──► coach.weaveward.com      Cloudflare Worker: the Next.js UI and its same-origin proxy
                 │                     (forwards /api/v1/* and /auth/* with an Access service token)
                 ▼
            coach-api.weaveward.com  Cloudflare Access, then the Tunnel
                 │
                 ▼                     outbound-only connection from the host
            DigitalOcean host        cloudflared ──► api:8080 ──► managed PostgreSQL
                                                     worker   ──► Chroma (same host), Gemini, R2
```

## Why it is split this way

The backend cannot run on Workers. It is a Go binary that shells out to Poppler's `pdftotext`, it keeps an always-on River worker, and River waits for jobs with PostgreSQL `LISTEN`/`NOTIFY`. Cloudflare Containers could run the API image, but container disk is ephemeral and instances sleep when idle, which rules out Chroma's index and the always-on worker.

The browser only ever talks to `coach.weaveward.com`. The Worker forwards `/api/v1/*` and `/auth/*` to the API, so the session cookie stays first-party and the API hostname is never used by a browser. That hostname is closed to everything except the Worker by Cloudflare Access.

## The artifacts

| Artifact | Built from | Runs |
|---|---|---|
| API image | `infrastructure/docker/api.Dockerfile`, context `services/api` | `api`, `worker`, `migrate`, `seed` and `knowledge-import`, all from one Alpine image with `pdftotext` |
| Worker bundle | OpenNext (`@opennextjs/cloudflare`) over `apps/web` | The web on Cloudflare Workers |
| Web image | `infrastructure/docker/web.Dockerfile`, context `apps/web` | The web on Docker: local development, and the `web-container` fallback below |

Every build carries the root `package.json` version. `make version` prints it, and the Makefile exports it as `APP_VERSION`, which compose passes as a build argument: the API image stamps it into every binary with `-ldflags`, and the web build inlines it through `next.config.ts`. The health endpoints report it, so a deployed build can be identified rather than assumed (see [Probes](#probes)).

## The web on Cloudflare Workers

The `weaveward.com` zone is on Cloudflare. A Worker script is limited to 3 MiB compressed on the Free plan and 10 MiB on Paid. This bundle is about 1.4 MiB compressed (`npm --prefix apps/web exec -- wrangler deploy --dry-run --config apps/web/wrangler.jsonc` after an OpenNext build prints it), so it fits the Free plan today. The Paid plan is still worth it once real coaches use the app: Free allows 10 ms of CPU time per request, and a server-rendered Next.js route can exceed that.

`apps/web/wrangler.jsonc` describes the Worker. It is named `coach-web`, serves `coach.weaveward.com` as a custom domain (Cloudflare creates the DNS record and the certificate on the first deploy), has no `workers.dev` or preview URL, runs with the `nodejs_compat` and `global_fetch_strictly_public` flags, keeps Workers Logs on, and sets `API_INTERNAL_URL`, `APP_ENV` and `LOG_LEVEL` as plain variables. `apps/web/open-next.config.ts` configures the OpenNext adapter.

1. Sign Wrangler in to the Cloudflare account that holds the zone: `npm --prefix apps/web exec -- wrangler login` on a workstation, or `CLOUDFLARE_API_TOKEN` and `CLOUDFLARE_ACCOUNT_ID` in CI
2. Deploy with `make cf-deploy`, which builds with OpenNext and deploys with Wrangler. Build on Linux, in CI or WSL: OpenNext does not support building on Windows
3. Store the Access service token once with `make cf-secrets`, which prompts for `CF_ACCESS_CLIENT_ID` and `CF_ACCESS_CLIENT_SECRET` and applies them at once. Until then Access refuses every request the Worker forwards, so do this before anyone uses the site
4. Check that `https://coach.weaveward.com/health` reports the new version

`make cf-preview` runs the same build in Wrangler's local runtime before a deploy. The build inlines `APP_VERSION`, which the Makefile exports, or reads the root `package.json` when it is unset.

From Windows, deploy through CI instead: the **Deploy web** workflow (`.github/workflows/deploy-web.yml`) runs only when started by hand from the Actions tab, typechecks, and runs `make cf-deploy` on Linux. It needs two repository secrets, `CLOUDFLARE_API_TOKEN` (an API token made from the "Edit Cloudflare Workers" template, limited to the account and the `weaveward.com` zone) and `CLOUDFLARE_ACCOUNT_ID`, and it runs in a GitHub environment named `production`, where a required reviewer can be added.

With the `global_fetch_strictly_public` compatibility flag, the Worker's request to `coach-api.weaveward.com` takes the same public path as any other client, so Access and the zone's security rules apply to it.

This is a private, sign-in only application, so it must not be indexed. The web serves `robots.txt` with `Disallow: /` and sends `X-Robots-Tag: noindex, nofollow` on every response: `next.config.ts` adds it to rendered pages and route handlers, and `public/_headers` to the static assets the Worker serves directly. Zone-wide crawler settings for `weaveward.com` apply to every hostname, including the public website, so this app does not rely on them.

Worker logs are in Workers Logs in the dashboard, or live with `wrangler tail`.

## The API, worker and Chroma on DigitalOcean

One Droplet runs `compose.yaml` with the production override `compose.prod.yaml`.

| Choice | Value |
|---|---|
| Image | Ubuntu LTS with Docker (the Docker 1-Click image), Docker Compose 2.24.4 or newer |
| Region | `SGP1`, the same region as the managed database and close to the academies in Indonesia |
| Size | 2 vCPU and 4 GB is a comfortable start: the Go processes are small, and Chroma holds a few thousand vectors |
| Disk | A Block Storage volume for Docker's data, which holds the Chroma index (and the database, when bundled) |
| Firewall | A Cloud Firewall with no inbound rule except SSH from your own address. The tunnel is outbound-only, so nothing else needs to be open |

What the production override changes, compared with local development:

- No container publishes a port on the host. Chroma (and a bundled database) are reachable only on the compose network, and the API only through the tunnel
- The frozen MinIO image never runs: objects go to R2 or Spaces, over TLS
- `api`, `worker` and the tools get only the credentials they use. The owner database URL and the tunnel token in `.env` are blanked for them
- Long-running services restart unless stopped, get 30 seconds to shut down gracefully, and rotate their logs at 5 files of 10 MB
- The web container is off, because the web runs on Workers. `COMPOSE_PROFILES=web-container` turns it back on as a fallback, served through the same tunnel at `http://web:3000`
- `COMPOSE_PROFILES=bundled-database` runs PostgreSQL on the host instead of a managed database, unpublished

First deploy, on the host:

```bash
git clone https://github.com/Riandra4trend/coach-AI.git
cp coach-AI/.env.production.example coach-AI/.env       # then fill it in
make -C coach-AI prod-config                             # fails on any missing value
make -C coach-AI prod-migrate
make -C coach-AI prod-up
make -C coach-AI prod-logs
```

Without `make` (`apt-get install make` adds it), each target is the compose command it wraps, for example `docker compose -f compose.yaml -f compose.prod.yaml up -d --build` with `APP_VERSION` exported from the root `package.json`.

The global coaching library is imported once on the host. Its originals are not in git, so `-fetch` downloads each one from its source and keeps it only when the checksum matches; the actor is an account that has already signed in. The sample academy seed refuses to run in production.

```bash
make -C coach-AI prod-knowledge-import EMAIL=you@example.com ARGS=-dry-run   # validate the manifest first
make -C coach-AI prod-knowledge-import EMAIL=you@example.com ARGS=-fetch     # download, upload and queue indexing
```

App Platform also works: `api` as a service with an internal port only, `worker` and `cloudflared` as workers, and Chroma on a small Droplet in the same VPC. It costs more for the same capacity, and the compose files describe the Droplet setup only.

## Cloudflare Tunnel and Access

1. In Cloudflare Zero Trust, open Networks, Tunnels, and create a Cloudflared tunnel named `coach-api`. Copy the token from its install command into `CLOUDFLARE_TUNNEL_TOKEN` in the host's `.env`
2. Add a public hostname to the tunnel: `coach-api.weaveward.com`, service type HTTP, URL `api:8080`. Cloudflare creates the proxied DNS record
3. In Access, add a self-hosted application for `coach-api.weaveward.com` with one policy whose action is Service Auth, and create a service token for it. The token's client id and secret become the Worker's secrets
4. Check it from anywhere: without the token headers Access refuses the request, and with them `/healthz` answers with the running version

```bash
curl -i https://coach-api.weaveward.com/healthz \
  -H "CF-Access-Client-Id: <client id>" -H "CF-Access-Client-Secret: <client secret>"
```

All traffic reaches the API from the Worker, so the connecting address the API sees belongs to Cloudflare rather than to the coach. The proxy therefore drops every inbound `cf-*` and `True-Client-IP` header, sets `X-Real-IP` to the visitor's `CF-Connecting-IP`, and adds the request id and the Access token. The API's per-client rate limit reads that address, and a browser cannot forge it, because only the Worker gets past Access. Keep the zone's "Add True-Client-IP header" managed transform off: the API reads `True-Client-IP` first, and on a request from the Worker it would name Cloudflare.

## Managed PostgreSQL

| Requirement | Why |
|---|---|
| PostgreSQL 18, or the newest the provider offers | Local development and the tests run 18. On an older major version, run the migrations against it in staging first |
| A database named `coach` | The connection strings below name it |
| Extensions `pgcrypto` and `btree_gist` | Created by the first migration as the owner user |
| An owner user that can `CREATE ROLE` | `migrate` creates the `coach_app` role, without `BYPASSRLS`, from `APP_DB_PASSWORD`, and grants it access after each run. On DigitalOcean that is `doadmin` |
| The application connects as `coach_app` | The API refuses to start as a superuser or a role with `BYPASSRLS`, because every tenant table relies on forced row-level security |
| A direct connection, not a transaction pool | River waits for jobs with `LISTEN`/`NOTIFY`, which a transaction-mode pool does not carry |
| At least 45 connections | `api` and `worker` each keep a pool of up to 20 connections, and `migrate` needs a few more while it runs |
| TLS | `sslmode=require` at least; `verify-full` with the provider's CA certificate is stronger |
| Trusted sources | Only the Droplet |
| Backups | The provider's daily backups and point-in-time recovery. A restore has to be rehearsed before it is needed |

`migrate` sets the `coach_app` password only when it creates the role. To rotate it later, change it with `ALTER ROLE` as the owner, then update `DATABASE_URL` and `APP_DB_PASSWORD` together.

## Object storage: R2 or Spaces

R2 is the default. Create a private bucket (for example `coach-documents`) and an R2 API token with Object Read and Write on that bucket only, then set:

| Variable | R2 | Spaces |
|---|---|---|
| `S3_ENDPOINT` | `<account id>.r2.cloudflarestorage.com` | `sgp1.digitaloceanspaces.com` |
| `S3_ACCESS_KEY`, `S3_SECRET_KEY` | The token's access key pair | A Spaces access key |
| `S3_BUCKET` | The bucket name | The Space name |

The endpoint is a host name without a scheme. The production override forces `S3_USE_SSL=true`. There is no region setting: the client asks the endpoint for the bucket's region, R2 signs under `auto` and accepts `us-east-1` for it, and Spaces reports its own. The API checks that the bucket exists at startup and creates it when it is missing, so create it in advance and keep the key scoped to it.

When the endpoint, the keys or the bucket are wrong, the API and the worker still start, but uploads and indexing are switched off and the log carries a `knowledge.storage_unavailable` warning with the cause. Check for it after the first deploy.

Objects are never public. Originals are read back by the API and the worker only.

## Google sign-in and Calendar

`PUBLIC_URL` is `https://coach.weaveward.com`. The API builds its OAuth redirect URIs from it and checks the origin of every write against it. Register both redirect URIs on the OAuth client in the Google Cloud console (APIs and Services, Credentials):

- `https://coach.weaveward.com/auth/google/callback`
- `https://coach.weaveward.com/auth/google-calendar/callback`

Keep `http://localhost:3000/auth/google/callback` and `http://localhost:3000/auth/google-calendar/callback` on a separate development client. The Calendar scopes (`calendar.events` and `calendar.calendarlist.readonly`) are sensitive, so Google has to verify the consent screen before external users can connect Calendar without an unverified-app warning.

## The 100 second limit

Cloudflare ends a proxied request when the origin sends nothing for 100 seconds and answers 524 (Enterprise plans can raise the limit). Every API call crosses that limit, because the Worker reaches the API through the proxied tunnel hostname.

- **JSON AI endpoints.** One Gemini call can take up to 150 seconds (`internal/ai/gemini.go`) under a 270 second request deadline (`cmd/api/main.go`). Curriculum generation, drafting a session, drafting all sessions, match reviews and analytics insights can therefore fail with 524 while the API is still working
- **The chat stream.** Its headers are flushed at once, but nothing is sent while the model classifies the question and runs tool rounds, so a silence of 100 seconds ends the stream

None of the mitigations is in place yet. From cheapest to most thorough: send a comment line on the chat stream every 15 to 20 seconds; move the long JSON endpoints to River jobs that the web polls, or stream them; and only then consider a plan with a longer timeout. Until then such a request fails with a 524, which the web shows as its timed-out message.

## Probes

| Probe | Endpoint | Answers |
|---|---|---|
| Liveness | `GET /healthz` on the API | `{"status":"ok","version":"<version>"}`. It never checks a dependency, because restarting a process does not fix a dead database |
| Readiness | `GET /ready` on the API | `{"status":"ready","version":"<version>","dependencies":[{"name":"database","status":"up"}]}`, or 503 with `not-ready` when PostgreSQL does not answer within 2 seconds |
| Web | `GET /health` on `coach.weaveward.com` | `{"status":"ok","version":"<version>"}`, never cached. It answers from the web alone, without calling the API |

The compose healthcheck of the `api` service calls `/ready`, so `cloudflared` and the web container start only once the API can reach its database. Point an external uptime monitor at `/ready` through the tunnel (with the Access service token), and compare the versions both sides report after every deploy.

## Order of operations

Migrations are forward-only and run as their own step before the new build serves traffic. `make prod-up` does it in that order: compose runs `migrate` to completion before it recreates `api` and `worker`, and `make prod-migrate` runs it on its own.

1. Merge to `main` with the version bump
2. On the host, pull the commit, then `make prod-migrate` and `make prod-up`
3. Deploy the web with `make cf-deploy`, or by starting the Deploy web workflow
4. Check that both health endpoints report the new version

The single API container is replaced in place, so a deploy has a few seconds of downtime. The web keeps serving and shows its server-unreachable message during that window.

## Rollback

Check out the previous release on the host and run `make prod-up`; redeploy the previous web build with Wrangler (`wrangler rollback` restores the previous Worker version). There is no down migration, so a rollback is safe only while the newer schema still serves the older code. Keeping that true is what the next section is for.

## Expand and contract

A migration may not break the build that is currently running. Split every incompatible change across two releases:

| Phase | Release | What it does |
|---|---|---|
| Expand | First | Add the new column or table, nullable or with a default. The new build writes both shapes |
| Contract | Second, once the first is live everywhere | Remove what nothing reads any more |

Renaming a column is therefore never one migration, and neither is dropping a column or tightening it to `NOT NULL`. Adding a table, an index, or a nullable column is safe in one release.

## Environment variables

`.env.example` is the local list and `.env.production.example` the production one. The API and the worker read theirs through `internal/config/config.go`, and refuse to start on a missing or malformed value rather than failing later in a request.

### API and worker

| Variable | Production | Notes |
|---|---|---|
| `APP_ENV` | `production` | `development`, `test` or `production`; unset means production |
| `PUBLIC_URL` | `https://coach.weaveward.com` | Must be HTTPS in production. Used for OAuth redirects, the same-origin check and redirects after sign-in |
| `API_ADDR` | `:8080` | Fixed by compose |
| `COOKIE_SECURE` | `true` | Defaults to true outside development; production refuses false |
| `DEV_AUTH` | `false` | The local sign-in. Allowed only in development |
| `LOG_LEVEL` | `info` | `trace`, `debug`, `info`, `warn`, `error` or `fatal`. Unset means `info` in production and `debug` elsewhere; any other value stops the process at startup |
| `LOG_FORMAT` | Unset | `json` or `text`. Unset means `text` in development and JSON elsewhere ([logging.md](logging.md)) |
| `DATABASE_URL` | `postgres://coach_app:...@<host>:25060/coach?sslmode=require` | Required. The `coach_app` role |
| `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET` | The production OAuth client | Both or neither. Without them sign-in with Google and Calendar are off |
| `TOKEN_ENCRYPTION_KEY` | 32 random bytes, base64 | Encrypts Calendar refresh tokens. Without it Calendar stays off |
| `GEMINI_API_KEY` | A key with billing enabled | Without it chat and drafts are unavailable and documents are indexed for keyword search only |
| `GEMINI_MODEL` | `gemini-3.5-flash` | The main model |
| `GEMINI_FALLBACK_MODELS` | `gemini-3-flash-preview,gemini-3.6-flash,gemini-3.1-flash-lite` | Tried in order when the main model is overloaded, rate limited or missing |
| `GEMINI_LIGHT_MODEL` | `gemini-3.1-flash-lite` | Intent classification and other small calls |
| `GEMINI_EMBEDDING_MODEL` | `gemini-embedding-001` | Changing it needs a new `INDEX_VERSION` and a re-index |
| `GEMINI_BASE_URL` | Empty | Only for a contract-test double or a proxy |
| `EMBEDDING_DIMENSIONS` | `768` | 128 to 3072, and must match the indexed vectors |
| `AI_REQUESTS_PER_DAY` | `100` | The daily AI request budget per organization, reset at midnight UTC |
| `CHROMA_URL` | `http://chroma:8000` | Fixed by compose |
| `CHROMA_TOKEN`, `CHROMA_TENANT`, `CHROMA_DATABASE` | Empty, `default_tenant`, `default_database` | Chroma is only reachable on the compose network |
| `INDEX_VERSION` | `v1` | A new value writes into a fresh collection |
| `S3_ENDPOINT`, `S3_ACCESS_KEY`, `S3_SECRET_KEY`, `S3_BUCKET` | See [Object storage](#object-storage-r2-or-spaces) | Without them uploads are refused |
| `S3_USE_SSL` | `true` | Forced by the production override |

### Migrations

| Variable | Production | Notes |
|---|---|---|
| `MIGRATION_DATABASE_URL` | The owner user, `doadmin` on DigitalOcean | Falls back to `DATABASE_URL` when unset |
| `APP_DB_PASSWORD` | `openssl rand -hex 24` | The `coach_app` password, used only when the role is created. No quotes or backslashes |
| `MIGRATIONS_DIR` | `/app/migrations` | Fixed in the image |

### Compose and the host

| Variable | Notes |
|---|---|
| `APP_VERSION` | Build argument for both images, exported by the Makefile from the root `package.json`. A plain `docker compose build` stamps `dev` |
| `CLOUDFLARE_TUNNEL_TOKEN` | The tunnel's token, given to `cloudflared` only |
| `COMPOSE_PROFILES` | Empty, or `bundled-database` and `web-container` |
| `POSTGRES_PASSWORD` | The bundled database's superuser password, only with `bundled-database` |
| `CHROMA_HOST_PORT` | Local development only: the host port Chroma is published on |

### Web

| Variable | Production | Notes |
|---|---|---|
| `API_INTERNAL_URL` | `https://coach-api.weaveward.com` | Where the proxy forwards `/api/v1` and `/auth`, read per request. `http://api:8080` in compose, `http://127.0.0.1:8080` when unset |
| `CF_ACCESS_CLIENT_ID`, `CF_ACCESS_CLIENT_SECRET` | The Access service token, as Worker secrets | Sent on every proxied request. Unset locally, where there is no Access in front of the API |
| `APP_ENV` | `production` | Names the environment in the web's log lines; falls back to `NODE_ENV` |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error` |
| `APP_VERSION` | Set at build time | The root `package.json` version, passed by the Makefile and the web image build; `dev` otherwise |

### Tests

| Variable | Enables |
|---|---|
| `TEST_DATABASE_URL` | The Go integration tests against a real PostgreSQL |
| `CHROMA_URL` | The Chroma contract tests |
| `S3_*` | The storage integration test |
| `BASE_URL` | The Playwright suite's target, `http://localhost:3000` by default |
