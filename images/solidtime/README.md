# solidtime

[solidtime](https://github.com/solidtime-io/solidtime) 0.24.0 (time tracker, Laravel + Filament, AGPL-3.0)
on FrankenPHP 1.14 / PHP 8.3, in Octane worker mode, on distroless. Postgres only. Replaces `solidtime/solidtime`.

## Differences from upstream

- No shell, apt, curl, git, vim, supervisor, supercronic, node or composer. Smaller attack surface and image
  (no shell or package manager for an attacker to use). `start-container` and `healthcheck` are PHP scripts.
- Same `CONTAINER_MODE` values (`http`, `horizon`, `scheduler`, `worker`), `WORKER_COMMAND` and
  `AUTO_DB_MIGRATE`. The `reverb` and `ssr` modes are not supported.
- Scheduler: a loop in `start-container` runs `schedule:run` every minute instead of supercronic. `worker` mode execs
  `WORKER_COMMAND` directly with no supervisor restart loop, so restart it with your orchestrator
  (e.g. `Restart=always`). `WORKER_COMMAND` is split on whitespace; there is no shell, so no quoting.
- PHP extensions: bcmath, gd (JPEG and PNG only), intl, pcntl, pdo_pgsql, redis, zip, opcache. Dropped: MySQL,
  LDAP, Kafka, FFI, bz2, APCu, exif, and gd's AVIF/WebP/FreeType. The app does not need them with Postgres.
- Caddy admin API and metrics are off (upstream's admin listens on 0.0.0.0:2019). Nothing here uses them.
- PHP settings: opcache 96M, no JIT (requests are I/O bound; JIT costs memory per worker). Defaults: 2 Octane
  workers, 3 FrankenPHP threads, `MAX_REQUESTS=500` (`OCTANE_WORKERS`, `FRANKENPHP_THREADS`, `MAX_REQUESTS`).
- Build-time caches: routes, views, events and Filament caches are built into the image. Only `config:cache` runs
  at start, because it depends on your environment. Compiled views live in `bootstrap/views`
  (`VIEW_COMPILED_PATH`) so a volume mounted on `storage` does not hide them.
- The vendor tree is pruned (tests, docs, source maps, AWS SDK services other than S3/STS/SSO) and installed with
  `--no-dev --classmap-authoritative`.
- Runs as uid/gid 1000 on port 8000.

## Using it

- Healthcheck: curl is not in the image. Use `healthcheck` (the same command name as upstream; it works in every
  mode), e.g. `docker run --health-cmd healthcheck ...`. Any curl-based healthcheck must change.
- Needs Postgres (`DB_CONNECTION=pgsql`); MySQL will not work.
- Files written to mounted volumes (e.g. `storage`) must be owned by uid/gid 1000.
- Healthcheck endpoint: `/health-check/up` on port 8000 (http mode).

## Security exceptions

None (no `.trivyignore`).
