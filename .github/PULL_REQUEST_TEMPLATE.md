## Type

<!-- one: new feat | refactor | fix | chore -->

- [ ] New feature / Refactor / Bug fix / Chore

## Summary

<!-- One short paragraph: what this PR does and why. Keep it concise; this is what appears in reports. -->

## Changelog

<!-- Human-readable, one verb-leading bullet per line. No implementation detail. For reporting. -->

- Added ...
- Refactored ...
- Fixed ...

## Migration / Env

<!-- Schema, env vars, contract or infra changes required. Write "None" if not applicable. -->

- [ ] Database migration in `services/api/migrations`
  - [ ] It is additive, or it is the contract phase of an expand and contract whose expand phase is already deployed (see [expand and contract](../docs/operations/deployment.md#expand-and-contract))
- [ ] API contract change in `packages/contracts/openapi.yaml`, with `apps/web/src/lib/openapi.d.ts` regenerated (`make generate-api`)
- [ ] New or renamed env vars (document in `.env.example`, `.env.production.example` and [deployment.md](../docs/operations/deployment.md#environment-variables))
- [ ] Infra / config change (compose, Dockerfiles, Cloudflare Worker, Tunnel or DNS)
- [ ] None

Notes: ...

## Breaking Changes / Feature Impact

<!-- Behavior that changes for existing users/callers, or a new capability unlocked. Write "None" if not applicable. -->

- None

## Version

<!-- Every PR bumps the root package.json version: patch for fix/chore/docs, minor for feature/refactor, major for breaking. It is what the health endpoints serve on the API and the web. -->

- [ ] Root `package.json` version bumped: `0.0.0` -> `0.0.0`

## Verification

- [ ] `gofmt -l` reports nothing (`make fmt-check`)
- [ ] `go vet ./...` passes (`make vet`)
- [ ] `go test ./...` passes (`make test`)
- [ ] `tsc --noEmit` passes (`make typecheck`)
- [ ] Lint (`make lint`) and Biome (`biome check` in `apps/web`) report nothing new
- [ ] `next build` passes (`make build`)

## Follow-up

<!-- Anything intentionally out of scope. Write "None" if not applicable. -->
