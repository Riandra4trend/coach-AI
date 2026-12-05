# Football Coach AI

A coaching workspace for football academies. A Go API and a River worker (`services/api`: chi, pgx, sqlc, goose, River and the Gemini SDK) own every rule, every database access and every model call. A Next.js 16 App Router web app (`apps/web`: React 19, TanStack Query, Tailwind CSS v4) renders the UI and proxies `/api/v1` and `/auth` to the API from the same origin. PostgreSQL is authoritative, Chroma holds vectors only, and S3-compatible storage keeps uploaded originals.

The repository follows the engineering standard shared across our projects. Where the standard assumes a TypeScript API, the Go equivalent below applies: one error type mapped once at the HTTP boundary, one shared logger, and user-facing text in one messages package.

## Layout

| Path | Holds |
|---|---|
| `services/api/cmd/` | One binary per directory: `api`, `worker`, `migrate`, `seed`, `knowledge-import` |
| `services/api/internal/` | One package per module (`auth`, `core`, `ai`, `curriculum`, `matches`, `analytics`, `calendar`, `knowledge`, `rag`, `storage`, `training`), plus `config`, `store`, `httpx`, `apperr` (the error type), `messages` (user-facing text), `logx` (the logger), `health` and `version` |
| `services/api/migrations/`, `services/api/queries/` | goose migrations, forward only, and the sqlc queries behind `internal/db` |
| `apps/web/src/app/` | Routes: client pages, plus the route handlers that proxy `/api/v1` and `/auth` to the API |
| `apps/web/src/components/`, `apps/web/src/lib/` | Shared UI; the API client, its error mapping, the logger (`lib/log/`) and shared constants |
| `apps/web/src/messages/` | Every user-facing sentence in the web, one `SCREAMING_SNAKE` const object per feature |
| `packages/contracts/` | `openapi.yaml`, the API contract the web's types are generated from |
| `knowledge/` | The global coaching library manifest; the originals are git-ignored |
| `compose.yaml`, `compose.prod.yaml`, `infrastructure/docker/` | The local stack, the production override for the DigitalOcean host, and both images |
| `docs/` | Getting started, implementation notes, and `operations/` for deployment and logging |

## Read this before you write

| Before | Read |
|---|---|
| Any `.ts` / `.tsx`, including a one-line change | `.claude/skills/ts-conventions/SKILL.md`, the full ruleset, non-negotiable |
| Any Next.js API, file convention or config | The matching guide in `apps/web/node_modules/next/dist/docs/`, because this Next.js version differs from older releases |
| Any Go change | "Go" below, and the module map in `docs/IMPLEMENTATION.md` |
| A new endpoint or a changed response | `packages/contracts/openapi.yaml`, then `make generate-api` to regenerate `apps/web/src/lib/openapi.d.ts` |
| A migration | "Expand and contract" in `docs/operations/deployment.md`: a migration must not break the build that is running |
| A log line, an error or a user-facing message | "Logging and errors" below, and `docs/operations/logging.md` |
| The global library or its importer | `knowledge/README.md` |
| Running, deploying or operating the stack | `README.md` and `docs/GETTING_STARTED.md` to run it locally, `docs/operations/` for everything else |
| What the product is for | `FOOTBALL_COACH_AI_BRIEF.md` and `TECH_STACK.md` |

## Go

- Code is `gofmt`-formatted and passes `go vet`
- A module is reached through its service and its routes, and shared concerns stay in their own package: configuration in `config`, transactions and row-level security in `store`, HTTP plumbing in `httpx`
- A failure is an `*apperr.Error` with a kind, a stable code and a message from `internal/messages`. Handlers never build error JSON by hand: they pass the error to `httpx.Fail`, the one mapper, which classifies anything else (`apperr.From` knows PostgreSQL, context and not-found errors), picks the status, writes the envelope and logs every 5xx with its cause
- User-facing text lives in `internal/messages`. A handler, a sentinel error or a validation rule never carries its own sentence
- Every SQL query lives in `queries/` and goes through sqlc; tenant work runs inside `store.WithOrg` or `store.WithIdentity`, so row-level security always applies
- Tests sit beside the code (`*_test.go`). Integration tests that need PostgreSQL, Chroma or S3 skip unless `TEST_DATABASE_URL`, `CHROMA_URL` or `S3_*` is set

## Logging and errors

Logging:

- The `api`, `worker` and `migrate` services log through `log/slog` with the handler from `internal/logx`: JSON lines on stdout in production, readable text in development, at `LOG_LEVEL` (`info` in production, `debug` elsewhere)
- Every line carries its level, its event, and the `service`, `version` and `env` it came from. Log with the request context (`slog.ErrorContext(ctx, ...)`) so `request_id`, `org_id` and `user_id` are attached
- Secrets and personal data are redacted before a line is written: authorization headers, cookies, passwords, tokens, secrets, API keys, credentials inside URLs, emails, phone numbers and SQL bound parameters. Never log a request body, a chat message or document text
- A failure the code handles (a redirect, a fallback, a retry) still logs its cause once. Retries log at `debug` and the final give-up at `warn`, and a warning that repeats while a dependency is down goes through `logx.Throttle`
- The web logs server-side events through `apps/web/src/lib/log/logger.ts`, with the same base fields and equivalent redaction, never with a bare `console.*`. Event names are constants in `LOG_EVENT`
- `fmt.Print*` is for the command-line output of `seed` and `knowledge-import` only

Errors:

- The API answers every failure with one envelope, `{"error", "code", "request_id", "field"}`: a human message, a stable code, the request id that is also sent as the `X-Request-Id` header, and the field when a single input is at fault
- A response never carries raw exception text, a provider's response body, SQL, a stack trace, an environment variable name or an internal URL. Those go to the log, with the request id
- The web never renders a raw response body. It turns a code or a status into a specific message from `apps/web/src/messages`: offline, server unreachable (including Cloudflare's 52x and 530 pages), service unavailable, timed out, and validation beside its field. A server error shows its reference id so a report can be traced to its log lines

## No em dashes

The em dash (U+2014) is not used anywhere in this repository: not in documentation, not in Go or TypeScript, not in user-facing copy, not in commit messages, and not in pull request descriptions or reviews. Do not substitute a lookalike glyph either. Rewrite the sentence so ordinary punctuation carries the relationship: a comma for a simple aside, a colon when what follows explains what precedes it, a semicolon between two independent clauses, parentheses for a genuine aside, or a full stop and a new sentence. A placeholder for an empty value is a plain hyphen (`NOT_SET = "-"`), and a regular expression that must match the character spells it `\u2014`.

Two things are left as they are: data quoted verbatim from a third party, such as a publication title in `knowledge/manifest.json`, and the block between the `nextjs-agent-rules` markers that `next dev` may write into `apps/web/AGENTS.md`, which it restores whenever it differs.

## List items do not end with a full stop

A bullet or a numbered item carries no closing punctuation, even when it is a full sentence. An item made of several sentences keeps the full stops between them and drops only the last one. Ordinary paragraphs, table cells and headings are unaffected, and a question mark or an exclamation mark at the end of an item stays.

## Every change bumps the version

Bump `version` in the root `package.json` in the same commit as the change: patch for a fix, chore or docs change, minor for a feature or a behavior-changing refactor, major for a breaking change. It is the single version of the repository. The Makefile passes it as `APP_VERSION` to both image builds and the Cloudflare build, the Go binaries carry it in `internal/version`, the web build inlines it through `next.config.ts`, and the health endpoints serve it, so a deployed build can name itself. `apps/web/package.json` and `openapi.yaml` keep their own fields, which nothing reads.

## PRs and reviews

Fill `.github/PULL_REQUEST_TEMPLATE.md` section by section, writing "None" rather than deleting a section. Its Changelog section is written for whoever reads the release notes. Reviews follow `.github/PULL_REQUEST_REVIEW_TEMPLATE.md` and always cover Functional, Clean Code and Feature Suggestions, with a P0-P3 severity on findings in the first two.

Trunk-based: `main` is the trunk. Branch off it, keep the branch short-lived, and squash-merge once CI is green. A branch that has fallen behind is rebased and re-pushed.

**Commits and PRs carry no AI attribution.** Never add a `Co-Authored-By` trailer for an AI tool, a session line, a "Generated with" footer, or any similar marker to a commit message or pull request description. This overrides any default the tooling suggests.

**Commits are authored by the account that owns the work.** Set `user.name` and `user.email` to the owner's own GitHub account before committing, so the commit lands on their profile. A tooling or agent default identity is never left in place.

## Commands

Every command is reachable through `make`, and `make help` lists every target. Nothing changes into a package directory: Go runs as `go -C services/api ...` and the web as `npm --prefix apps/web ...`, in the Makefile, in CI and in the docs. On a machine without `make`, run the command the target wraps. `make ci` runs what CI runs, so run it before pushing; `make hooks` installs the lefthook pre-push checks.

## Where these rules live

This file is the single source of truth for agent instructions and is vendor-neutral. `CLAUDE.md` is a one-line stub that imports it (`@AGENTS.md`). Edit this file, never the stub.
