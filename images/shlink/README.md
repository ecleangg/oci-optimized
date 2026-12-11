# shlink

[Shlink](https://github.com/shlinkio/shlink) 5.1.9 (MIT) with RoadRunner on PHP 8.5 and Alpine 3.25, published as `ghcr.io/ecleangg/shlink`. Shlink source is unpatched.

## Differences from upstream

- **SQLite and PostgreSQL only.** Omits `pdo_mysql`, `pdo_sqlsrv`, and `msodbcsql` (MySQL, MariaDB, and SQL Server are unsupported).
- **Minimal PHP on `scratch`.** Installs only the Alpine PHP packages Shlink requires into an empty root and copies them onto `scratch`, leaving out `apk`, the package database, and the `docker-php` toolchain.
- **Updated RoadRunner.** Fetches RoadRunner 3.3.2 from upstream releases instead of upstream's 3.0.1 (which carries a `HIGH` `golang.org/x/net` CVE).
- **Pruned Composer install.** Runs `composer install --no-dev --classmap-authoritative` and strips tests and docs from `vendor`.
- **Tuned opcache.** Enables opcache for RoadRunner workers (`validate_timestamps=0`, 24 MB, JIT disabled to save memory on I/O-bound redirects). Because timestamp validation is off, code changes require rebuilding the image. The installer runs without opcache, and preloading is disabled.
- **Compatible entrypoint.** Mirrors upstream's flow (`shlink-installer init` for migrations, optional initial API key, and optional GeoLite download, followed by `rr serve`) and supports `*_FILE` secret variables through Shlink.
- **BusyBox shell, no `curl`.** Retains BusyBox for the shell entrypoint (`wget` is available; `curl` is omitted).
- **Non-root and platform.** Runs as UID/GID `1001` on port `8080`, `linux/amd64` only. Tune workers with `WEB_WORKER_NUM` and `TASK_WORKER_NUM`.

## Usage

- Configure with standard Shlink variables (`DEFAULT_DOMAIN`, `IS_HTTPS_ENABLED`, `DB_DRIVER=sqlite|postgres`, `INITIAL_API_KEY`, `GEOLITE_LICENSE_KEY`).
- **Health check:** Probe `GET /rest/health` externally or with BusyBox `wget` (`curl` is not installed).
- When using SQLite, mount a writable directory owned by UID `1001`.

## Security exceptions

None (no `.trivyignore`).
