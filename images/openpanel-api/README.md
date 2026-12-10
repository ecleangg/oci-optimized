# openpanel-api

[OpenPanel](https://github.com/Openpanel-dev/openpanel) v3.33.0 API and queue worker in one image, built from the `v3.33.0` tag. Upstream image: `lindesvard/openpanel-api`. Licence AGPL-3.0-only.

## Differences from upstream

- **Built from source.** Upstream's v3 images are supporters-only; this one is built from the public AGPL source. Application code is unpatched.
- **Distroless, no shell, curl or package manager.** Bun 1.4.5 on `gcr.io/distroless/cc-debian13` (glibc is needed for Prisma's engine). Runs as uid/gid 65532.
- **Pruned.** Production closure of the API only, without sourcemaps, typings, markdown, tests, musl native variants, Next.js, esbuild, TypeScript, vite/vitest, the Prisma CLI in the app tree and other databases' Prisma wasm.
- **Dependency overrides.** `overrides.json` forces fixed releases of packages the upstream lockfile pins vulnerable (for example express, ws, undici, protobufjs, js-yaml, nodemailer 10, sharp 0.35, `@hyperdx/node-opentelemetry`). The lockfile re-resolves with them. Dropped once upstream's lock does.
- **Prisma engine paths are set by env** (`PRISMA_QUERY_ENGINE_LIBRARY`, `PRISMA_SCHEMA_ENGINE_BINARY`), because distroless has no openssl or ldconfig for Prisma to probe. The Prisma CLI and schema engine live separately in `/opt/prisma`, used only for migrations.
- **Migrations are a one-shot**, `/app/migrate.ts`, not run at boot by default of this recipe: set `AUTOMATIC_MIGRATIONS=false` once it has run.
- The `code-migrations` directory is owned by the runtime user, because the ClickHouse code migration writes an SQL dump there. Nothing else is writable.

## Using it

- `ROLE=api|worker|all` as upstream; default command `bun run src/main.ts`. Port 3000.
- Run `bun /app/migrate.ts` once per release (Prisma `migrate deploy`, then the ClickHouse code migrations) with `DATABASE_URL`, `DATABASE_URL_DIRECT`, `CLICKHOUSE_URL` and `REDIS_URL` set: `docker run --rm <image> /app/migrate.ts`.
- Health: `GET /healthcheck` (api), `GET /healthz/ready` (worker). Checked from outside; curl-based healthchecks cannot run in this image.
- v3 needs a Kafka-compatible broker (the smoke test uses Redpanda) besides Postgres, Valkey and ClickHouse. v2 data is not migrated by this image.

## Security exceptions

None (no `.trivyignore`).

Not determined from the files: whether `AUTOMATIC_MIGRATIONS` defaults to true in upstream's code (the Dockerfile and smoke test only set it to false).
