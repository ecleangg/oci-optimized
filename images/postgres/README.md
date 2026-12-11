# postgres

PostgreSQL 19.0 on Debian `trixie-slim` with pgBackRest 2.60.1, `hypopg`, and `pgvector` 0.8.7. Upstream: [postgres/postgres](https://github.com/postgres/postgres) (compared against `postgres:19.0-trixie`).

## Differences from upstream

- **Bundled extensions.** Installs `pgBackRest`, `pgvector`, `hypopg`, and contrib modules (`pg_stat_statements`, `auto_explain`) from the PostgreSQL APT repository. `shared_preload_libraries` is unset by default; pass it with `-c` (for example, `-c shared_preload_libraries=pg_stat_statements,auto_explain`). PoWA and its extensions are omitted.
- **Pruned runtime.** Removes Patroni, JIT/LLVM (`postgresql-19-jit` — keep `jit=off` or unused), Perl, Python, `systemd`, `postgresql-common`, `apt`/`dpkg` binaries, setuid files, docs, man pages, translations, and LLVM bitcode.
- **Minimal package install.** Unpacks packages directly with `dpkg` and drops `postgresql-common`-only `postinst` scripts so that dependency tree is never installed. Preserves `/var/lib/dpkg/status` for accurate vulnerability scanning, and overlays newer security updates during the build.
- **Locales.** Includes only glibc `C.UTF-8` and compiled `en_US.UTF-8` (matching the official image's default collation). Clusters using other libc collations will not start.
- **Custom entrypoint.** `docker-entrypoint.sh` runs directly as UID/GID `999` with no `gosu`, so `PGDATA` must already be owned by UID `999`. Initializes the cluster with the built-in `C.UTF-8` locale provider and `scram-sha-256` host authentication only when `PGDATA` has no `PG_VERSION`. Omits `/docker-entrypoint-initdb.d`. Other commands (`pgbackrest`, `psql`) run directly.
- **Shell kept, `curl` removed.** Removes `curl` (update any backup scripts that call HTTP APIs with `curl`). Keeps `/bin/sh` because `archive_command` and `restore_command` execute through a shell.
- **Upstream defaults preserved.** `listen_addresses = '*'`, `PGDATA=/var/lib/postgresql/data`, port `5432`, and `STOPSIGNAL SIGINT`.

## Usage

- **New cluster:** Set `POSTGRES_PASSWORD` or `POSTGRES_PASSWORD_FILE` (required). Optional: `POSTGRES_USER`, `POSTGRES_DB`, `POSTGRES_INITDB_ARGS`.
- **Existing cluster:** Ensure the data directory is owned by UID `999` and uses `C.UTF-8` or `en_US.UTF-8` collation.
- **Health check:** No built-in `HEALTHCHECK`; run `pg_isready` externally.

## Security exceptions

None (no `.trivyignore`).
