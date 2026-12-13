# solidtime

[solidtime](https://github.com/solidtime-io/solidtime) 0.24.0 (AGPL-3.0) on FrankenPHP 1.14 / PHP 8.3 in Octane worker mode on distroless. PostgreSQL only; replaces `solidtime/solidtime`.

## Differences from upstream

- **Distroless, no shell or supervisor.** Removes `/bin/sh`, `apt`, `curl`, `git`, `vim`, `supervisord`, `supercronic`, Node, and Composer to minimize size and attack surface. `start-container` and `healthcheck` are pure PHP scripts.
- **Supported modes.** Supports `CONTAINER_MODE` values `http`, `horizon`, `scheduler`, and `worker`, plus `WORKER_COMMAND` and `AUTO_DB_MIGRATE`. `reverb` and `ssr` modes are unsupported.
- **Scheduler and worker behavior.** `scheduler` runs `schedule:run` every minute inside `start-container` instead of `supercronic`. `worker` execs `WORKER_COMMAND` directly without a supervisor loop, so rely on your orchestrator's restart policy. `WORKER_COMMAND` splits on whitespace without shell quoting.
- **Scoped PHP extensions.** Includes `bcmath`, `gd` (JPEG and PNG only), `intl`, `pcntl`, `pdo_pgsql`, `redis`, `zip`, and `opcache`. Drops MySQL, LDAP, Kafka, FFI, `bz2`, APCu, `exif`, and GD AVIF/WebP/FreeType support.
- **Caddy admin disabled.** Disables the Caddy admin API and metrics endpoint (upstream listens on `0.0.0.0:2019`).
- **Tuned PHP and Octane defaults.** Configures opcache at 96 MB with JIT off (requests are I/O-bound; JIT adds per-worker memory). Defaults to 2 Octane workers, 3 FrankenPHP threads, and `MAX_REQUESTS=500` (override via `OCTANE_WORKERS`, `FRANKENPHP_THREADS`, and `MAX_REQUESTS`).
- **Build-time caches.** Prebuilds route, view, event, and Filament caches during the image build; only `config:cache` runs at startup. Stores compiled views in `bootstrap/views` (`VIEW_COMPILED_PATH`) so mounting `storage` does not shadow them.
- **Pruned `vendor`.** Installs with `--no-dev --classmap-authoritative` and drops tests, docs, sourcemaps, and unused AWS SDK services (keeping S3, STS, and SSO).
- **Non-root defaults.** Runs as UID/GID `1000` on port `8000`.

## Usage

- Requires PostgreSQL (`DB_CONNECTION=pgsql`); MySQL is unsupported.
- Mounted volumes (such as `storage`) must be owned by UID/GID `1000`.
- **Health check:** Use the built-in `healthcheck` binary (works in all modes, e.g., `docker run --health-cmd healthcheck ...`) or probe `GET /health-check/up` on port `8000` in `http` mode. `curl` is not installed.

## Security exceptions

None (no `.trivyignore`).
