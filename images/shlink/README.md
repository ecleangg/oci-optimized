# shlink

[Shlink](https://github.com/shlinkio/shlink) 5.1.9 (MIT) with the RoadRunner runtime on PHP 8.5 and Alpine 3.25, published as `ghcr.io/ecleangg/shlink`. Shlink itself is unpatched.

## Differences from upstream

- **Databases:** SQLite and PostgreSQL only. No `pdo_mysql`, `pdo_sqlsrv` or `msodbcsql`, so MySQL, MariaDB and SQL Server do not work.
- **PHP extensions:** only those Shlink uses. PHP comes from Alpine packages installed into an empty root, then copied to `scratch`: no apk, no package database, no docker-php toolchain.
- **RoadRunner 3.3.2** is a fetched release binary (upstream's image ships 3.0.1, which carries a HIGH `golang.org/x/net` CVE).
- **Composer** install uses `--no-dev --classmap-authoritative`; tests and docs are stripped from `vendor`.
- **opcache enabled** for the RoadRunner workers (`validate_timestamps=0`, 24M, JIT off). Why: JIT costs memory and gains little on a redirect service. Because timestamps are not validated, code changes need a new image, not a file edit. The installer step runs without opcache. No preloading (Shlink ships no preload file).
- **Entrypoint** is a copy of upstream's flow: `shlink-installer init` (migrations, optional initial API key, optional GeoLite download), then `rr serve`. It reads the `_FILE` variants through Shlink.
- **busybox stays** because the entrypoint is a shell script. There is no curl; `wget` is available from busybox.
- **uid/gid 1001**, port 8080. Default web and task workers are 2 and 1 in the smoke test; set `WEB_WORKER_NUM` and `TASK_WORKER_NUM` to change them.
- **linux/amd64 only.**

## Using it

- Use Shlink's normal environment variables (`DEFAULT_DOMAIN`, `IS_HTTPS_ENABLED`, `DB_DRIVER` = `sqlite` or `postgres`, `INITIAL_API_KEY`, `GEOLITE_LICENSE_KEY`).
- Health endpoint: `/rest/health`. Use a `wget`-based or external check; curl is not present.
- SQLite needs a writable location for the database file owned by uid 1001.

## Security exceptions

None (no `.trivyignore`).

## Not determined

The PostgreSQL path was not exercised locally (per the PR); only SQLite was. Default worker counts were not shown outside the smoke env.
