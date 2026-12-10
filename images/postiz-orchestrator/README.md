# postiz-orchestrator

The Postiz orchestrator (Temporal worker and cron). Built from [gitroomhq/postiz-app](https://github.com/gitroomhq/postiz-app) tag `v2.26.2` (AGPL-3.0-only). Image: `ghcr.io/ecleangg/postiz-orchestrator`, linux/amd64 only.

Upstream ships one container (pm2 running nginx, the backend, the frontend and the orchestrator). Here each service is its own image: `postiz-backend`, `postiz-orchestrator`, `postiz-frontend`.

## Differences from upstream

- **Sentry CPU profiling removed** (`0001-sentry-no-profiling.patch`). `@sentry/profiling-node` is a native addon that Bun cannot load and that costs memory. Sentry itself stays; only the profiler integration is dropped.
- **Prisma 6.19 on the pg driver adapter, `engineType=client`** (`0002-prisma-driver-adapter.patch`). The client runs the query compiler (wasm) on `@prisma/adapter-pg`, so the Rust query engine (about 20 MB, needs openssl) is neither shipped nor loaded. The generated client's `query_compiler_bg.wasm` is copied explicitly because the file tracer cannot see it.
- **Temporal workflow bundle built at image build** (`0003-temporal-prebuilt-workflow-bundle.patch`). Upstream bundles the workflows with webpack at every start (seconds of CPU and a few hundred MB). With `TEMPORAL_WORKFLOW_BUNDLE` set (the image sets it to `/app/workflow-bundle.js`), the worker loads the prebuilt bundle; unset, the original `workflowsPath` behaviour is unchanged.
- **Node, not Bun.** The Temporal worker runs workflows in `vm` contexts and loads a native core-bridge, neither of which Bun supports.
- **Split from pm2 and nginx.**
- **Traced `node_modules`.** Upstream keeps every app's dependencies in one root `package.json`, so the image copies only what `@vercel/nft` traces from the entry point (plus whole package directories for packages that read data files by path), without build tools, other platforms' binaries, source maps, type declarations and docs.
- **Distroless base, non-root.** `gcr.io/distroless/nodejs22-debian13`, uid 65532, no shell.

## Using it

- Port 3002. `GET /health/status` answers 200 `{"status":"ok"}` when Temporal is reachable.
- Environment (as set by the smoke test): `DATABASE_URL`, `REDIS_URL`, `TEMPORAL_ADDRESS`, `JWT_SECRET`, `FRONTEND_URL`, `NEXT_PUBLIC_BACKEND_URL`. Everything else is upstream's configuration.
- The database schema is applied by the migration job of `postiz-backend`; this image ships no Prisma CLI.

## Security exceptions

`.trivyignore` lists these, each with its reason:

- `@temporalio/core-bridge` 1.15.0 embeds Rust crates with advisories: `zip` (CVE-2026-115905, CVE-2026-115909), `quinn-proto` (CVE-2026-31812, GHSA-4w2j-m93h-cj5j) and `rustls-webpki` (GHSA-82j2-j2ch-gfr8). The version is pinned by upstream's `nestjs-temporal-core`; 1.28 is a 13-minor jump. The worker only dials our own Temporal server over gRPC, opens no QUIC endpoint, parses no CRLs and extracts no zip archives.
