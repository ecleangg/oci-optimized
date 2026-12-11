# twenty

[Twenty CRM](https://github.com/twentyhq/twenty) 2.70.0 (AGPL-3.0-only; upstream also ships commercial Enterprise files) server and worker in a single image, built from tag `twenty/v2.70.0`. Upstream image: `twentycrm/twenty`.

## Differences from upstream

- **Node on `scratch`.** Ships only the Node 26 binary (Alpine musl) and its shared libraries (no shell, `npm`, `yarn`, `psql`, `curl`, Python, or setuid binaries), cutting image size from ~1110 MiB to ~500 MiB. Upstream's optional Python local code interpreter is unavailable. (Bun is not used because the compiled server cannot load its ESM-only `file-type` dependency under Bun.)
- **Non-root permissions.** Runs as UID/GID `1000` with a read-only app tree; only `/app/packages/twenty-server/.local-storage` is writable (used with `STORAGE_TYPE=local`).
- **One-shot migrations.** Removes boot-time migrations and cron registration from the entrypoint. The entrypoint is plain `node`; run `/app/migrate.mjs` as a separate job before starting services.
- **Strict upgrade exit codes.** `migrate.mjs` exits non-zero if `upgrade` or `cron:register:all` fails (upstream only logs a warning).
- **Trimmed `googleapis`.** Retains only the `gmail`, `calendar`, `people`, and `oauth2` clients (out of ~340 upstream clients) with a minimal `index.js`, saving ~57 MB. Other `google.<api>()` clients are unavailable.
- **Pruned `node_modules`.** Keeps production dependencies only, removing sourcemaps, type definitions, markdown, test/docs/example directories, the `sentry` CLI, `@lingui/format-po`, `@lingui/conf`, and `cloudflare/src`.
- **Security dependency overrides.** Upgrades `tar` to 8.0.5 and `unzipper` to 0.12.5 to fix multiple `HIGH` advisories and a zip-slip issue until upstream updates its lockfile.
- **No baked-in heap limit.** Configure Node heap limits per role via `NODE_OPTIONS`.

## Usage

- Single image, three commands (`ENTRYPOINT` is `node`):
  - **Server (includes frontend):** `dist/main` (default)
  - **Worker:** `dist/queue-worker/queue-worker`
  - **Migrations:** `/app/migrate.mjs`
- Run `/app/migrate.mjs` once per release before starting the server and worker, passing `PG_DATABASE_URL` and `REDIS_URL`. It also initializes an empty database. (`DISABLE_DB_MIGRATIONS` and `DISABLE_CRON_JOBS_REGISTRATION` are unnecessary.)
- Exposes port `3000`. **Health check:** Probe `GET /healthz` externally; no `HEALTHCHECK` or `curl` is included.
- Set `NODE_OPTIONS=--max-old-space-size=<MiB>` below your container memory limit (roughly `1280` for the server and `512` for the worker).
- Requires PostgreSQL with `uuid-ossp`, `unaccent`, and `citext` extensions, plus Redis/Valkey configured with `noeviction`.
- When jumping across several minor versions (for example, 2.62 to 2.70), back up PostgreSQL first; stepwise upgrades may be required.

## Security exceptions

None (no `.trivyignore`).
