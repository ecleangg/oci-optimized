# postiz-orchestrator

Postiz orchestrator (Temporal worker and cron), built from [gitroomhq/postiz-app](https://github.com/gitroomhq/postiz-app) tag `v2.26.2` (AGPL-3.0-only) and published as `ghcr.io/ecleangg/postiz-orchestrator` (`linux/amd64` only).

Upstream bundles Nginx, the backend, the frontend, and the orchestrator into one `pm2` container. This repository splits them into three images: `postiz-backend`, `postiz-orchestrator`, and `postiz-frontend`.

## Differences from upstream

- **Sentry CPU profiling removed** (`0001-sentry-no-profiling.patch`). Drops the `@sentry/profiling-node` native addon to reduce memory usage while keeping Sentry error reporting intact.
- **Prisma 6.19 on `@prisma/adapter-pg`** (`0002-prisma-driver-adapter.patch`). Uses `engineType = "client"` with the Wasm query compiler so the ~20 MB Rust query engine (and its OpenSSL dependency) is neither shipped nor loaded. Explicitly copies `query_compiler_bg.wasm` because file tracing does not detect it.
- **Prebuilt Temporal workflow bundle** (`0003-temporal-prebuilt-workflow-bundle.patch`). Upstream runs webpack on every startup, costing seconds of CPU and hundreds of MB of RAM. With `TEMPORAL_WORKFLOW_BUNDLE=/app/workflow-bundle.js` set by default, the worker loads the prebuilt bundle; unsetting it restores upstream's `workflowsPath` behavior.
- **Security overrides** (`0004-security-overrides.patch`). Pins `axios` 1.21.0, `parse5` 8.1.1 and `domutils` 4.1.0, the fixed releases of what upstream's lockfile pins vulnerable; the Dockerfile restores the exports `domutils` 4 dropped, which `cheerio` needs.
- **Node.js runtime.** Runs on Node because Temporal workflows execute in `vm` contexts and load a native `core-bridge` addon that Bun does not support.
- **No bundled proxy or supervisor.** Removes `pm2` and Nginx.
- **Traced `node_modules`.** Uses `@vercel/nft` to copy only files reachable from the entrypoint (plus package directories that read assets by path), dropping build tools, foreign-platform binaries, sourcemaps, type definitions, and docs.
- **Distroless base.** Runs on `gcr.io/distroless/nodejs22-debian13` as UID `65532` with no shell.

## Usage

- Exposes port `3002`; `GET /health/status` returns HTTP 200 (`{"status":"ok"}`) when Temporal is reachable.
- Core environment variables: `DATABASE_URL`, `REDIS_URL`, `TEMPORAL_ADDRESS`, `JWT_SECRET`, `FRONTEND_URL`, and `NEXT_PUBLIC_BACKEND_URL`.
- Apply database schema changes using `postiz-backend`; this image does not ship the Prisma CLI.

## Security exceptions

`.trivyignore` suppresses the following advisories:

- **`@temporalio/core-bridge` 1.15.0** embeds Rust crates with advisories in `zip` (`CVE-2026-115905`, `CVE-2026-115909`), `quinn-proto` (`CVE-2026-31812`, `GHSA-4w2j-m93h-cj5j`), and `rustls-webpki` (`GHSA-82j2-j2ch-gfr8`). Pinned by upstream's `nestjs-temporal-core` (1.28 is a 13-minor jump). The worker only connects to a configured Temporal server over gRPC and never exposes QUIC, parses CRLs, or extracts zip archives.
