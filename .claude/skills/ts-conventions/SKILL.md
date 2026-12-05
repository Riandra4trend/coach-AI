---
name: ts-conventions
description: Apply this project's TypeScript conventions. Load this BEFORE writing or editing any .ts/.tsx file in apps/web, including a one-line change, and re-check it before calling the work done. Covers the React component signature (`const X: FC<TProps> = (props): ReactElement =>`, props read as `props.x`), Next.js file conventions (default exports, client pages, route handlers), arrow functions only, no plain strings (user-facing copy in src/messages, domain keys in named const objects), 200-line file limit, logic/UI separation, T/I/E naming prefixes, conditionals and collections, API errors mapped to messages with a reference id, the structured logger instead of console, explicit return types everywhere, and no em dashes anywhere in the repository.
---

# TypeScript conventions

Non-negotiable rules for every `.ts`/`.tsx` file written or edited in `apps/web`. They follow the shared engineering standard, with the Next.js specifics spelled out where the framework dictates a shape.

Read the whole file before writing code, and run through it again before calling the work done; the rule most often missed on the second pass is **no plain strings**.

Much of the existing code predates these rules (`function` declarations, destructured props, inline copy). A new file follows them fully. An edit to an existing file follows them in the code it touches and introduces no new violation; converting the rest of a file belongs in its own change, not in a fix.

## React component signature

Every component is written exactly like this:

```tsx
export const ErrorNotice: FC<TErrorNoticeProps> = (props): ReactElement => {
	return <p role="alert">{props.message}</p>;
};
```

Three parts, all required:

1. The const carries `FC`, or `FC<TProps>` when the component takes props
2. The return type `ReactElement` is still written out, even though `FC` implies it
3. **Props are never destructured in the parameter list.** The parameter is a single `props`, and values are read as `props.message`

The one case that destructures is a props type with defaults or a rest element, where the destructuring moves to the first line of the body and the rest element is named `rest`, never `props`:

```tsx
export const Card: FC<ComponentProps<"section">> = (props): ReactElement => {
	const { className = "", ...rest } = props;
	return <section className={`card ${className}`} {...rest} />;
};
```

### Next.js file conventions

Next.js requires a default export from `page.tsx`, `layout.tsx`, `error.tsx`, `global-error.tsx`, `not-found.tsx` and the other file conventions. Declare the arrow const first and export it on its own line. Route handler methods and the segment config Next.js reads follow the same arrow rule:

```ts
export const GET = (): Response => Response.json(body, { headers: { [HTTP_HEADER.CACHE_CONTROL]: CACHE_CONTROL.NO_STORE } });
```

`"use client"` stays on the first line of a client component file. Read the matching guide in `node_modules/next/dist/docs/` before using a Next.js API, because this version differs from older releases.

## Arrow functions only

Every function is an arrow function assigned to a `const`. The `function` keyword is not used: not for components, not for pages, not for route handlers, not for helpers. **The one exception is generators**, because an arrow function cannot be a generator.

## No plain strings

Every string that carries meaning is named by a shared constant and referenced from there.

**User-facing copy** (labels, headings, button text, status text, error messages, empty states, aria labels) lives in `src/messages/<feature>/message.ts`: one `SCREAMING_SNAKE` const object per feature, declared `as const`, re-exported from `src/messages/index.ts`.

```ts
export const ERROR_MESSAGE = {
	OFFLINE: "You are offline. Check your internet connection, then try again.",
	REFERENCE_LABEL: "Reference:",
} as const;
```

Components and hooks import the constant. They never contain the sentence itself.

**Domain keys and enum-like values** (statuses, roles, error codes, query keys, header names, storage keys, log event names) live in a const object beside their domain, with the union type derived from it:

```ts
export const HEALTH_STATUS = { OK: "ok" } as const;
export type THealthStatus = (typeof HEALTH_STATUS)[keyof typeof HEALTH_STATUS];
```

Reference the constant at **every** call site, including `z.literal(...)`, comparison arms and object literals: rename a value and a stale literal still compiles, silently never matching.

**Exempt:** Tailwind and CSS class strings inside `className`, route paths handled by the router, and the literal values Next.js requires in segment config (`export const dynamic = "force-dynamic"`).

## File size

200 lines max per file. Split by responsibility (one component, one hook, one helper per file), not by chopping a large file in half. The generated `src/lib/openapi.d.ts` is exempt.

## Separate logic from UI

Components render. Nothing else.

- Data fetching, mutations, derived state and event handling live in a hook (`use-*.ts`) beside the component or in `src/lib/`, never inline in JSX
- A page calls hooks and renders; it does not call `fetch` or `useQuery` itself

## No comments

Code has to read clearly enough that a comment adds nothing. Rename, extract or restructure instead. A non-obvious external constraint belongs in the pull request description or a document under `docs/`.

## No em dashes

The rule and the rewrites that replace it are in `AGENTS.md`, and they cover source files and copy too. A placeholder for an empty value is the shared `NOT_SET = "-"` constant, and a regular expression that must match the character spells it `\u2014`.

## Naming prefixes

- `T` for anything declared with `type`: `TSession`, `TApiFailure`, `TErrorNoticeProps`
- `I` only for a literal `interface` declaration, which is rare
- `E` for enums and for error classes: `EApiError`

Every type alias, interface, enum and error class carries its prefix.

## No inline object types on inputs

A parameter is never typed with an object literal. Input shapes come from the zod schemas beside their form, from the generated OpenAPI types in `src/lib/openapi.d.ts`, or from a named `T` type, and a function takes exactly that type.

## Errors

The API answers every failure with one envelope: `{ error, code, request_id, field }`, where `error` is a human message and `code` is stable. The web never renders a raw response body, an exception message, or the text of an HTML error page from a proxy:

- The API client turns a failure into an `EApiError` (`src/lib/api-error.ts`) that carries the status, the code, the field and the request id
- The message shown comes from `src/messages`: offline, server unreachable (including Cloudflare's 52x and 530 pages), service unavailable or timed out, signed out, forbidden, not found, conflict, and validation shown beside its field
- A server error (5xx) shows its reference id, so a report can be matched to the API's log lines

## Logging

Server-side code (route handlers, the proxy) logs through `logger` in `src/lib/log/logger.ts`, never a bare `console.*`: `logger.warn(LOG_EVENT.UPSTREAM_UNREACHABLE, fields)`. Each line carries `time`, `level`, `event`, `service`, `version` and `env`, honours `LOG_LEVEL`, and is redacted before it is written; `logger.throttled` keeps a repeating failure to one line per window. Event names are constants in `LOG_EVENT`. Secrets, cookies, tokens and personal data are never logged. Client components do not log; they show a message.

## Conditionals and collections

The standard uses `ts-pattern` (`match(...).with(...).exhaustive()`) for anything with more than one meaningful case and `@mobily/ts-belt` (`A`, `D`) instead of native array and object methods. Once either is a dependency of `apps/web`, use it as the standard describes. Until then write plain, readable code: an early-return guard, a lookup object typed with `Record<TKey, TValue>` instead of an `if`/`else` chain or a `switch`, and no nested ternaries. A plain ternary for a single true/false branch is always fine.

## Explicit return types

Every function, arrow function and method declares its return type. Never rely on inference: not for one-liners, not for hooks, not for anything exported.

```ts
const isServerError = (status: number): boolean => status >= 500;
```
