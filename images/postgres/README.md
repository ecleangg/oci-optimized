# postgres

PostgreSQL 19.0 on Debian trixie-slim with pgBackRest 2.60.1, hypopg and pgvector 0.8.7.
Upstream: https://github.com/postgres/postgres (compared with `postgres:19.0-trixie`).

## Differences from upstream

- Extra packages from the PostgreSQL apt repository: pgBackRest, pgvector, hypopg. Contrib is included (pg_stat_statements, auto_explain). `shared_preload_libraries` is not set; pass it with `-c` (production: `pg_stat_statements,auto_explain`; hypopg is not preloaded). PoWA and its extensions are not included.
- Removed: Patroni, JIT/LLVM (`postgresql-19-jit`, so keep `jit=off` or leave it unused), perl, python, systemd, postgresql-common, apt and dpkg binaries, setuid files, docs, man pages, translations and LLVM bitcode. This keeps the image small.
- Packages are unpacked with dpkg and the postinst scripts that only call postgresql-common are dropped, so that dependency tree never installs. `/var/lib/dpkg/status` still lists every package, so scanners see them.
- Security updates newer than the pinned base digest are unpacked over it at build time.
- Locales: glibc C.UTF-8 and a compiled en_US.UTF-8 only. The official image uses en_US.UTF-8, and a cluster whose `datcollate` names a missing locale will not start.
- Different entrypoint (`docker-entrypoint.sh`, bash): runs as uid/gid 999 with no gosu, so the data volume must already be owned by 999. It runs initdb only when `PGDATA` has no `PG_VERSION`, with the builtin C.UTF-8 locale provider and scram-sha-256 for host connections. There is no `/docker-entrypoint-initdb.d`. Any other command (`pgbackrest`, `psql`) runs as given.
- `curl` is gone. Backup scripts that called it (for example against the Patroni API) need changing. The shell stays, because `archive_command` and `restore_command` run through `/bin/sh`.
- Same as upstream: `listen_addresses = '*'`, `PGDATA=/var/lib/postgresql/data`, port 5432, `STOPSIGNAL SIGINT`.

## Using it

- Empty data directory: set `POSTGRES_PASSWORD` or `POSTGRES_PASSWORD_FILE` (required, otherwise it exits). Optional: `POSTGRES_USER`, `POSTGRES_DB`, `POSTGRES_INITDB_ARGS`.
- Existing data directory: it must be owned by uid 999. If the cluster uses libc collation other than C.UTF-8 or en_US.UTF-8, this image cannot open it.
- No `HEALTHCHECK`; use `pg_isready` from outside.

## Security exceptions

None: there is no `.trivyignore`.
