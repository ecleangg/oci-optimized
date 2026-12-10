# postiz-frontend

The Postiz web UI (Next.js). Built from [gitroomhq/postiz-app](https://github.com/gitroomhq/postiz-app) tag `v2.26.2` (AGPL-3.0-only). Image: `ghcr.io/ecleangg/postiz-frontend`, linux/amd64 only.

Upstream ships one container (pm2 running nginx, the backend, the frontend and the orchestrator). Here each service is its own image: `postiz-backend`, `postiz-orchestrator`, `postiz-frontend`.

## Differences from upstream

- **Next.js `output: 'standalone'`** (`0001-next-standalone.patch`). The server is `server.js` plus a traced `node_modules` instead of the whole workspace; `outputFileTracingRoot` is the monorepo root, so the layout is `apps/frontend/server.js`. Browser and server source maps are dropped (Sentry upload is off: no auth token in the image).
- **Node, not Bun.** Bun was measured on the same build: same size, more idle memory (93 against 69 MiB).
- **Trimmed trace.** The standalone trace pulls in Prisma (the page code imports the client but never opens a database) and sharp's musl libvips; the Rust query engine, Prisma's wasm and the musl libvips are removed.
- **Split from pm2 and nginx.** Nothing in this image proxies `/api` to the backend: put a proxy in front that routes `/api` to `postiz-backend` and everything else to this service.
- **Distroless base, non-root.** `gcr.io/distroless/nodejs22-debian13`, uid 65532, no shell.

## Using it

- Port 4200 (`PORT=4200`, `HOSTNAME=0.0.0.0`). `GET /` answers a 307 redirect; `/auth/login` answers 200.
- No migration step: this image never opens a database.

## Security exceptions

None. The image has no `.trivyignore`.
