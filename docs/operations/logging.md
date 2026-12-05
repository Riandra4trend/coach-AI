# Logging

## Where logs go

The Go services (`api`, `worker` and `migrate`) and the web's server side (the proxy and the route handlers) write one line per event to stdout and nothing else. Neither opens a connection to a log service, and that is deliberate. The `seed` and `knowledge-import` commands are run by hand and print a readable report instead.

A process that ships its own logs owns delivery: retries, buffering, and what to do when the log service is down. The platform already solves that. It reads stdout for every container, keeps reading while the application is busy, and does not lose the last lines when the process dies. An application that posts its own logs tends to drop exactly the lines written during the incident you are investigating.

So collection is the platform's job:

| Where | Collector |
|---|---|
| Local Docker stack | Docker's default log driver: `make logs` |
| DigitalOcean host | Docker's `json-file` driver, rotated at 5 files of 10 MB per container by `compose.prod.yaml`: `make prod-logs`. A shipper (Vector, Fluent Bit, or a hosted agent) can read the same files without the application knowing |
| Cloudflare Worker (the web's server side) | Workers Logs in the dashboard, or live with `wrangler tail` |

## The web's logger

The web logs through `apps/web/src/lib/log/logger.ts`, never a bare `console.*`. Its lines carry `time`, `level`, `event` (from the `LOG_EVENT` constants, such as `proxy.upstream_unreachable`), `service` (`coach-web`), `version` and `env`, plus the request id when there is one. The proxy takes Cloudflare's `CF-Ray` id when there is one, otherwise a well-formed inbound `X-Request-Id`, otherwise a new id, and sends it to the API, which keeps it: the same id names the request in Cloudflare's logs, the web's and the API's. It redacts before writing (secret-looking keys, credentials inside URLs, emails and phone numbers), honours `LOG_LEVEL` (`debug`, `info`, `warn` or `error`; `info` in production and `debug` elsewhere), writes readable text in development and JSON elsewhere, and throttles a failure that repeats, counting what it suppressed. The browser does not log: it shows a message.

The Go processes name the event in `msg`, slog's own key, and the web in `event`, so a query across both matches either field.

## Format

| `APP_ENV` | Format |
|---|---|
| `production`, `test` | JSON, one object per line |
| `development` | Text (`key=value`), readable in a terminal |

`LOG_FORMAT=json` or `LOG_FORMAT=text` overrides the default, which is how a collector setup is tested locally.

## What every line carries

| Field | Meaning |
|---|---|
| `time`, `level`, `msg` | When, how severe, and the event: a stable dotted name such as `http.request`, `http.request_failed` or `health.not_ready` that a query can match |
| `service` | The process that wrote it: `api`, `worker` or `migrate` |
| `env` | `APP_ENV` |
| `version` | The version stamped into the binary at build time, `dev` when it was built without one |
| `request_id` | The request being handled. It is taken from an inbound `X-Request-Id` when that is well formed and generated otherwise, returned in the `X-Request-Id` response header, and repeated in every error envelope |
| `org_id`, `user_id` | The organization and user, once the request is authenticated |
| `error` | The cause of a failure, scrubbed as described below |

The shared handler lives in `services/api/internal/logx`. Code logs through `log/slog` with the request context (`slog.ErrorContext(ctx, ...)`), so the request, organization and user ids are attached without being passed around. River's own lines (job errors, retries, rescues), goose's migration progress and `net/http`'s server errors go through the same handler, so nothing on stdout is in another format. River's routine `info` lines (queue job counts every 30 seconds, and retries the workers already log with their document or event) are lowered to `debug`, while its warnings and errors keep their level. The worker adds `worker.job_discarded` for a job that used its last attempt and `worker.job_panicked` for a job that panicked, both at `error`.

The API writes one `http.request` line per request with the method, the route pattern, the path, the status, the duration in milliseconds and the bytes written; the health probes log theirs at `debug`. Every 5xx answer also writes `http.request_failed` with its cause, while 4xx answers are logged at `debug` as `http.request_rejected`. A panic is caught, logged as `http.panic` with its stack, and answered with the generic error envelope.

## Level

`LOG_LEVEL` accepts `trace`, `debug`, `info`, `warn`, `error` and `fatal`. Unset, it is `info` in production and `debug` everywhere else, and a value outside that list stops the process at startup rather than being ignored. Raise it to `debug` in production only briefly: the access log already writes a line per request, and debug adds the rejected requests and the probes.

## Redaction

Logs that stay on one machine are one thing; logs shipped to a service other people can read are another. Every attribute passes through `logx.Redact` before it is written, in two layers.

| Layer | Rule | Why |
|---|---|---|
| Key | An attribute whose name contains `password`, `passwd`, `secret`, `apikey`, `authorization`, `cookie`, `credential`, `privatekey`, `connectionstring`, `email` or `phone`, ends in `token` or `pwd`, or is `dsn`, `args`, `params` or `sqlargs` (with their spelling variants), is replaced by `[redacted]` | A bearer token, a session cookie or an API key is a working credential, and SQL bound parameters carry whatever the user typed |
| Value | Every string, error, URL and `Stringer` value is scrubbed: the credentials inside a URL, bearer tokens, `key=value` secrets, email addresses (`[redacted-email]`) and phone numbers (`[redacted-phone]`) | A secret or a personal detail can arrive under any name, most often inside an error message |

Identifiers that are whole UUIDs pass through unchanged, so organization, user and record ids stay usable for an investigation.

### Connection URLs

A connection URL carries its password in the middle of a string. The value layer already removes it, and `logx.ConnectionURL` does the same explicitly where a URL is logged on purpose: it keeps the host and port readable and censors anything that does not parse as a URL, because a value that was expected to be a URL and is not is exactly the case where guessing is wrong.

Redaction is not a substitute for not logging a secret. Request bodies, chat messages, document text and tokens are never logged, and a field with a new name is covered only when its name or its value matches the rules above.

## Noise

| Situation | Rule |
|---|---|
| A failure the code handles itself (an error redirect, a fallback to keyword search, a retry) | Still writes one line with its cause, so nothing fails silently |
| A retry | Each attempt at `debug`, the final give-up at `warn` |
| A warning that repeats while a dependency is down | Throttled with `logx.Throttle`: the first occurrence per key and interval at its level, the rest at `debug` |

## Following one request

Every API response carries its request id in `X-Request-Id`, and the web shows it as the reference on a server error. When a coach reports a failure with that reference, find its lines with:

```bash
docker compose -f compose.yaml -f compose.prod.yaml logs --since 24h api | grep '"request_id":"<reference>"'
```

## What is not here

Metrics, tracing and alerting. Once the JSON lines are shipped somewhere queryable, error rates and latency can be derived from the access log, and OpenTelemetry is the vendor-neutral way in when tracing is needed.
