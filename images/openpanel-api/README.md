# openpanel-api

[OpenPanel](https://github.com/Openpanel-dev/openpanel) v3.33.0 API and queue worker in a single image, built from tag `v3.33.0` (AGPL-3.0-only). Upstream image: `lindesvard/openpanel-api`.

## Differences from upstream

- **Built from public source.** Upstream v3 images are supporters-only; this image builds directly from the public AGPL source with no application patches.
- **Distroless runtime.** Runs Bun 1.4.5 on `gcr.io/distroless/cc-debian13` (glibc is required for Prisma's engine) as UID/GID `65532`, with no shell, `curl`, or package manager.
- **Pruned dependencies.** Keeps only the production dependency tree for the API, stripping sourcemaps, type definitions, markdown, tests, musl native variants, Next.js, esbuild, TypeScript, Vite/Vitest, the Prisma CLI inside the app tree, and unused database Prisma Wasm engines.
- **Security overrides.** `overrides.json` pins patched versions for vulnerable transitive dependencies in the upstream lockfile (such as `express`, `ws`, `undici`, `protobufjs`, `js-yaml`, `nodemailer`, `sharp`, and `@hyperdx/node-opentelemetry`). Overrides are removed as upstream updates its lockfile. `domutils` 4.1.0 dropped exports that `cheerio`'s selectors call, so the build adds them back.
- **Explicit Prisma paths.** Sets `PRISMA_QUERY_ENGINE_LIBRARY` and `PRISMA_SCHEMA_ENGINE_BINARY` because distroless lacks `openssl` and `ldconfig` for Prisma auto-detection. The Prisma CLI and schema engine live in `/opt/prisma` for migrations only.
- **One-shot migrations.** Migrations do not run on container boot unless `MIGRATE_ON_START=true` is set with `/app/start.ts`. Otherwise run `/app/migrate.ts` as a separate job and set `AUTOMATIC_MIGRATIONS=false` on API/worker containers.
- **Secrets via `env-exec`.** The entrypoint is `/env-exec /usr/local/bin/bun`: it loads `KEY=VALUE` lines from `/run/secrets/app.env` (or `ENV_EXEC_FILE`) into the environment, then replaces itself with Bun. A missing file is ignored.
- **Migrate on start.** `/app/start.ts` runs the same steps as `migrate.ts` first when `MIGRATE_ON_START=true` (exit 1 on failure), then starts the server in the same process as `bun run src/main.ts` does from `/app/apps/api`; signal handling is the server's own.
- **Minimal write access.** Only `code-migrations` is writable by the runtime user (required for ClickHouse SQL dumps during code migrations).

## Usage

- Exposes port `3000`; default command is `bun run src/main.ts`. Set `ROLE=api`, `ROLE=worker`, or `ROLE=all` as in upstream.
- Platforms without a job concept: run the api app with command `[/env-exec, /usr/local/bin/bun, /app/start.ts]` and `MIGRATE_ON_START=true`; run the worker app from the same image with `ROLE=worker` and no migrations.
- Or run migrations once per release as a separate job before starting services:

  ```sh
  docker run --rm \
    -e DATABASE_URL=... \
    -e DATABASE_URL_DIRECT=... \
    -e CLICKHOUSE_URL=... \
    -e REDIS_URL=... \
    ghcr.io/ecleangg/openpanel-api:<tag> /app/migrate.ts
  ```

- **Health check:** Probe `GET /healthcheck` (API) or `GET /healthz/ready` (worker) externally; `curl` is not installed.
- OpenPanel v3 requires a Kafka-compatible broker (e.g., Redpanda) alongside PostgreSQL, Valkey/Redis, and ClickHouse. This image does not migrate v2 data.

## Security exceptions

None (no `.trivyignore`).
