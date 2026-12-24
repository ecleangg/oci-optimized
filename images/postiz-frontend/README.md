# postiz-frontend

Postiz Next.js web UI, built from [gitroomhq/postiz-app](https://github.com/gitroomhq/postiz-app) tag `v2.26.2` (AGPL-3.0-only) and published as `ghcr.io/ecleangg/postiz-frontend` (`linux/amd64` only).

Upstream bundles Nginx, the backend, the frontend, and the orchestrator into one `pm2` container. This repository splits them into three images: `postiz-backend`, `postiz-orchestrator`, and `postiz-frontend`.

## Differences from upstream

- **Next.js standalone output** (`0001-next-standalone.patch`). Ships `apps/frontend/server.js` with a traced `node_modules` tree instead of the full monorepo workspace. Drops browser and server sourcemaps (Sentry upload is disabled).
- **Security overrides** (`0002-security-overrides.patch`). Pins `parse5` 8.1.1, the fixed releases of what upstream's lockfile pins vulnerable.
- **Node.js runtime.** Runs on Node rather than Bun; benchmarking showed identical image size with lower idle memory on Node (69 MiB vs. 93 MiB).
- **Trimmed trace.** Removes unused Prisma Rust query engines, Prisma Wasm files, and `sharp`'s musl `libvips` pulled in by page imports.
- **No bundled proxy or supervisor.** Removes `pm2` and Nginx; put a reverse proxy in front to route `/api` to `postiz-backend` and all other traffic here.
- **Distroless base.** Runs on `gcr.io/distroless/nodejs22-debian13` as UID `65532` with no shell.

## Usage

- Exposes port `4200` (`PORT=4200`, `HOSTNAME=0.0.0.0`). `GET /` returns HTTP 307; `GET /auth/login` returns HTTP 200.
- Requires no database migration step.

## Security exceptions

None (no `.trivyignore`).
