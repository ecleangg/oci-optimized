# twenty

[Twenty CRM](https://github.com/twentyhq/twenty) 2.70.0, server and worker in one image, built from the `twenty/v2.70.0` tag. Upstream image: `twentycrm/twenty`. Licence AGPL-3.0-only (upstream also ships commercial "Enterprise" files).

## Differences from upstream

- **No shell, npm, yarn, psql, curl, python or setuid binaries.** The final image is `scratch` plus the Node binary and its libraries, to keep the attack surface and size small (about 500 MiB against 1110 MiB for upstream). Python was only used by upstream's optional local code interpreter, which is not available here.
- **Runs as uid/gid 1000.** The app tree is read-only to that user; `/app/packages/twenty-server/.local-storage` is writable (only used with `STORAGE_TYPE=local`).
- **No migrations at boot.** Upstream's entrypoint script migrates and registers cron jobs on start. Here the entrypoint is plain `node`, and migrations are a separate one-shot, `node /app/migrate.mjs` (see below). This keeps start-up fast and removes the need for a shell.
- **Failed upgrades fail the job.** `migrate.mjs` exits non-zero if `upgrade` or `cron:register:all` fails; upstream's entrypoint only warns.
- **Trimmed `googleapis`.** Only the gmail, calendar, people and oauth2 clients are kept (about 340 generated clients upstream), with a replaced `index.js`. Other Google APIs cannot be used through `google.<api>()`. Saves about 57 MB.
- **Pruned `node_modules`.** Production dependencies only; sourcemaps, typings, markdown, package-level test/docs/example folders, the `sentry` CLI, `@lingui/format-po` and `@lingui/conf` and `cloudflare/src` are removed.
- **Forced dependency fixes.** `tar` 8.0.5 and `unzipper` 0.12.5 replace the lockfile's `tar` 7.x and `unzipper` 0.12.3 (many HIGH advisories and a zip-slip). Dropped once upstream's lockfile does.
- **No heap flag baked in.** Upstream's setting is not carried over.
- Runtime is Node 26 on Alpine's musl. Bun is not used because the compiled server cannot load its ESM-only dependency `file-type` there.

## Using it

- One image, three commands (the command picks the role, as upstream):
  - server (serves the frontend): `node dist/main` (default)
  - worker: `node dist/queue-worker/queue-worker`
  - migrations: `/app/migrate.mjs` (image entrypoint is `node`)
- Run `migrate.mjs` once per release, before starting the server and worker, with the same `PG_DATABASE_URL` and `REDIS_URL`. On an empty database it also sets it up. Upstream's `DISABLE_DB_MIGRATIONS` and `DISABLE_CRON_JOBS_REGISTRATION` have nothing to disable here.
- Port 3000. Health: `GET /healthz`, checked from outside; there is no `HEALTHCHECK` and no curl in the image, so curl-based container healthchecks must move to the orchestrator or a sidecar.
- Set `NODE_OPTIONS=--max-old-space-size=<MiB>` below the container limit (the Dockerfile suggests about 1280 for the server, 512 for the worker).
- Twenty needs Postgres with `uuid-ossp`, `unaccent` and `citext`, and Redis/Valkey without key eviction (`noeviction`), as upstream.
- Jumping several minors (for example 2.62 to 2.70): back up Postgres first; stepwise upgrades may be needed.

## Security exceptions

None (no `.trivyignore`).
