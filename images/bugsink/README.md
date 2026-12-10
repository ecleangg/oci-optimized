# bugsink

[Bugsink](https://github.com/bugsink/bugsink) 2.7.3 (PolyForm Shield 1.0.0) from the PyPI wheel on `gcr.io/distroless/python3-debian13` (Python 3.13), published as `ghcr.io/ecleangg/bugsink`. The licence text is in `/licenses/bugsink`.

## Differences from upstream

- **SQLite only.** No `mysqlclient` or `psycopg`, so no MySQL or PostgreSQL. Why: no database client libraries to ship.
- **No `ee/` directory** (proprietary licence), no hosted settings (`settings/personal`). Also removed: tests, non-English Django locales, `django.contrib.gis`, tailwind app templates, pip, `bin` scripts and static sources.
- **No shell.** `start.py` replaces upstream's `monofy` command. It runs the checks, both migrations and `prestart`, then starts gunicorn and snappea, forwards SIGTERM/SIGINT to both and exits if either dies.
- **All writes go under `/data`**: the snappea queue database, the ingest store (`INGEST_STORE_BASE_DIR`) and the wake-up calls directory. Upstream keeps the last two in `/tmp`. This allows a read-only root filesystem and keeps queued events together with their payloads across restarts. Each path can still be overridden by env (`SNAPPEA_DATABASE_PATH`, `INGEST_STORE_BASE_DIR`, `SNAPPEA_WAKEUP_CALLS_DIR`).
- **At most 2 gunicorn workers** by default; set `WEB_CONCURRENCY` to change it. Why: lower memory.
- **Static files and bytecode are built at image build time**; at run time only the collected static files are served.
- **uid/gid 14237**, same as upstream, so volumes written by the upstream image stay readable.
- **No pip, curl or setuid binaries.**

## Using it

- Port 8000; mount a volume at `/data`.
- Set `SECRET_KEY` and `BASE_URL` (the smoke test also sets `PHONEHOME=false`). Other settings follow upstream's Docker configuration template, which this image appends to.
- Healthcheck: `/accounts/login/` over HTTP, from outside the container. Curl-based checks inside the container will not work.
- Existing SQLite data from the upstream image can be reused; MySQL/PostgreSQL setups cannot.

## Security exceptions

None (no `.trivyignore`).
