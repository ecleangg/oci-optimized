# bugsink

[Bugsink](https://github.com/bugsink/bugsink) 2.7.3 (PolyForm Shield 1.0.0), built from the PyPI wheel onto `gcr.io/distroless/python3-debian13` (Python 3.13) and published as `ghcr.io/ecleangg/bugsink`. The license text is at `/licenses/bugsink`.

## Differences from upstream

- **Windows symbolication (patched).** [`patches/0001`](patches/0001-pe-symbolication.patch) symbolicates SDK events whose debug image is a PE with a PDB (sentry-rust's `symbolic` images); upstream does so only for minidumps and Mach-O. [`test/smoke.sh`](test/smoke.sh) checks it end to end.
- **SQLite only.** Omits `mysqlclient` and `psycopg` (no MySQL or PostgreSQL support) to avoid shipping database client libraries.
- **Pruned package tree.** Removes the proprietary `ee/` directory, hosted settings (`settings/personal`), tests, non-English Django locales, `django.contrib.gis`, Tailwind app templates, `pip`, `bin` scripts, and static source files.
- **No shell.** `start.py` replaces upstream's `monofy` entrypoint: it runs system checks, applies migrations, runs `prestart`, starts Gunicorn and Snappea, forwards `SIGTERM`/`SIGINT` to both, and exits if either process dies.
- **Events have a maximum age if you set one.** With `MAX_EVENT_AGE_DAYS`, `start.py` runs upstream's `vacuum` every day at 03:40 UTC: events older than that, and issues without events that were last seen before it, are deleted. Upstream has the setting but nothing that runs the command. Debug files are left alone.
- **All runtime writes stay under `/data`.** Places the Snappea queue database, ingest store (`INGEST_STORE_BASE_DIR`), and wake-up directory under `/data` (upstream writes the last two to `/tmp`). This supports a read-only root filesystem and keeps queued events alongside their payloads across restarts. Override any path via `SNAPPEA_DATABASE_PATH`, `INGEST_STORE_BASE_DIR`, or `SNAPPEA_WAKEUP_CALLS_DIR`.
- **Lower memory defaults.** Caps Gunicorn at 2 workers by default; override with `WEB_CONCURRENCY`.
- **Build-time assets.** Compiles Python bytecode and collects static files during the image build.
- **Permissions and surface.** Runs as UID/GID `14237` (matching upstream for volume compatibility) with no `pip`, `curl`, or setuid binaries.

## Usage

- Exposes port `8000`; mount a persistent volume at `/data`.
- Set `SECRET_KEY` and `BASE_URL` (set `PHONEHOME=false` to disable phone-home checks). Other settings follow upstream's Docker configuration template.
- **Secrets from a file.** Starts through [env-exec](../env-exec), which loads `KEY=VALUE` lines from `/run/secrets/app.env` (if present) into the environment, so `SECRET_KEY`, `CREATE_SUPERUSER` or `EMAIL_HOST_PASSWORD` need not be in the container config.
- **Health check:** Probe `GET /accounts/login/` externally. In-container `curl` checks will not work.
- Existing upstream SQLite data directories work without changes; MySQL and PostgreSQL setups are unsupported.

## Security exceptions

None (no `.trivyignore`).
