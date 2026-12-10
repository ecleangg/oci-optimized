# postiz-backend

The Postiz API (NestJS). Built from [gitroomhq/postiz-app](https://github.com/gitroomhq/postiz-app) tag `v2.26.2` (AGPL-3.0-only). Image: `ghcr.io/ecleangg/postiz-backend`, linux/amd64 only.

Upstream ships one container (pm2 running nginx, the backend, the frontend and the orchestrator). Here each service is its own image: `postiz-backend`, `postiz-orchestrator`, `postiz-frontend`.

## Differences from upstream

- **Sentry CPU profiling removed** (`0001-sentry-no-profiling.patch`). `@sentry/profiling-node` is a native addon that Bun cannot load and that costs memory. Sentry itself stays; only the profiler integration is dropped.
- **Prisma 6.19 on the pg driver adapter, `engineType=client`** (`0002-prisma-driver-adapter.patch`). The client runs the query compiler (wasm) on `@prisma/adapter-pg`, so the Rust query engine (about 20 MB, needs openssl) is neither shipped nor loaded. The generated client's `query_compiler_bg.wasm` is copied explicitly because the file tracer cannot see it.
- **Node, not Bun.** Bun was tried and is not shipped: it needed libstdc++ (distroless/cc), react and react-dom whole, the googleapis docs directory and a patch for music-metadata's `require` export, and it was never confirmed clean on the smoke endpoints.
- **No boot-time `prisma db push`.** Upstream runs it at every start; here the schema is applied by a one-shot run of this image (see below).
- **Split from pm2 and nginx.** Nothing in this image proxies: route `/api` to this service.
- **Traced `node_modules`.** Upstream keeps every app's dependencies in one root `package.json`, so the image copies only what `@vercel/nft` traces from the entry point (plus whole package directories for packages that read data files by path), without build tools, other platforms' binaries, source maps, type declarations and docs.
- **Distroless base, non-root.** `gcr.io/distroless/nodejs22-debian13`, uid 65532, no shell.

## Using it

- Port 3000. `GET /auth/can-register` answers 200 (used by the smoke test as the readiness check).
- Environment (as set by the smoke test): `DATABASE_URL`, `REDIS_URL`, `TEMPORAL_ADDRESS`, `JWT_SECRET`, `FRONTEND_URL`, `NEXT_PUBLIC_BACKEND_URL`. Everything else is upstream's configuration.
- Migration job, before each rollout (same image, another command):

```sh
docker run --rm -e DATABASE_URL=... ghcr.io/ecleangg/postiz-backend:<tag> \
  node_modules/prisma/build/index.js db push --skip-generate --schema schema/schema.prisma
```

  The image keeps the Prisma CLI, its schema wasm and the schema engine for this job; the Rust query engine and other databases' wasm are removed.
- Prisma moved from 6.5.0 to 6.19.3: run the migration job against a copy of the database first.

## Security exceptions

`.trivyignore` lists these, each with its reason:

- `@temporalio/core-bridge` 1.15.0 embeds Rust crates with advisories: `zip` (CVE-2026-115905, CVE-2026-115909), `quinn-proto` (CVE-2026-31812, GHSA-4w2j-m93h-cj5j) and `rustls-webpki` (GHSA-82j2-j2ch-gfr8). The version is pinned by upstream's `nestjs-temporal-core`; 1.28 is a 13-minor jump. The worker only dials our own Temporal server over gRPC, opens no QUIC endpoint, parses no CRLs and extracts no zip archives.
- `graphql-scalars` 1.25.0 (CVE-2026-115887) comes from `@copilotkit/runtime`; the fix is a 2.x major. The ReDoS needs the PhoneNumber scalar in a schema, which Postiz does not use.
- `effect` (CVE-2026-121707) and `deepmerge-ts` (CVE-2026-40345) come only from `@prisma/config`, loaded by the Prisma CLI in the migration job, not on the API's request path.
