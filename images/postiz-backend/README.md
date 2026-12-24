# postiz-backend

Postiz NestJS API, built from [gitroomhq/postiz-app](https://github.com/gitroomhq/postiz-app) tag `v2.26.2` (AGPL-3.0-only) and published as `ghcr.io/ecleangg/postiz-backend` (`linux/amd64` only).

Upstream bundles Nginx, the backend, the frontend, and the orchestrator into one `pm2` container. This repository splits them into three images: `postiz-backend`, `postiz-orchestrator`, and `postiz-frontend`.

## Differences from upstream

- **Sentry CPU profiling removed** (`0001-sentry-no-profiling.patch`). Drops the `@sentry/profiling-node` native addon to reduce memory usage while keeping Sentry error reporting intact.
- **Prisma 6.19 on `@prisma/adapter-pg`** (`0002-prisma-driver-adapter.patch`). Uses `engineType = "client"` with the Wasm query compiler so the ~20 MB Rust query engine (and its OpenSSL dependency) is neither shipped nor loaded. Explicitly copies `query_compiler_bg.wasm` because file tracing does not detect it.
- **Security overrides** (`0003-security-overrides.patch`). Pins `axios` 1.21.0, `parse5` 8.1.1, `domutils` 4.1.0 and `probe-image-size` 7.5.0, the fixed releases of what upstream's lockfile pins vulnerable; the Dockerfile restores the exports `domutils` 4 dropped, which `cheerio` needs.
- **Node.js runtime.** Runs on Node rather than Bun (Bun required `libstdc++`, full React packages, `googleapis` docs, and module patches without passing smoke checks cleanly).
- **One-shot schema sync.** Removes boot-time `prisma db push`; run migrations explicitly before rolling out (see below).
- **No bundled proxy or supervisor.** Removes `pm2` and Nginx; route `/api` to this service from your reverse proxy.
- **Traced `node_modules`.** Uses `@vercel/nft` to copy only files reachable from the entrypoint (plus package directories that read assets by path), dropping build tools, foreign-platform binaries, sourcemaps, type definitions, and docs.
- **Distroless base.** Runs on `gcr.io/distroless/nodejs22-debian13` as UID `65532` with no shell.

## Usage

- Exposes port `3000`; readiness check is `GET /auth/can-register` (HTTP 200).
- Core environment variables: `DATABASE_URL`, `REDIS_URL`, `TEMPORAL_ADDRESS`, `JWT_SECRET`, `FRONTEND_URL`, and `NEXT_PUBLIC_BACKEND_URL`.
- Run schema sync before each rollout using the same image:

  ```sh
  docker run --rm -e DATABASE_URL=... ghcr.io/ecleangg/postiz-backend:<tag> \
    node_modules/prisma/build/index.js db push --skip-generate --schema schema/schema.prisma
  ```

  The image retains the Prisma CLI, schema Wasm, and schema engine for this job while stripping the Rust query engine and unused database Wasm modules.
- Because Prisma is upgraded from 6.5.0 to 6.19.3, test the schema push against a database copy first.

## Security exceptions

`.trivyignore` suppresses the following advisories:

- **`@temporalio/core-bridge` 1.15.0** embeds Rust crates with advisories in `zip` (`CVE-2026-115905`, `CVE-2026-115909`), `quinn-proto` (`CVE-2026-31812`, `GHSA-4w2j-m93h-cj5j`), and `rustls-webpki` (`GHSA-82j2-j2ch-gfr8`). Pinned by upstream's `nestjs-temporal-core` (1.28 is a 13-minor jump). The service only connects to a configured Temporal server over gRPC and never exposes QUIC, parses CRLs, or extracts zip archives.
- **`graphql-scalars` 1.25.0** (`CVE-2026-115887`), pulled in by `@copilotkit/runtime` (fix requires a 2.x major). ReDoS requires the `PhoneNumber` scalar, which Postiz does not use.
- **`effect` (`CVE-2026-121707`) and `deepmerge-ts` (`CVE-2026-40345`)**, pulled in only by `@prisma/config` for the one-shot Prisma CLI migration job, not on the API request path.
