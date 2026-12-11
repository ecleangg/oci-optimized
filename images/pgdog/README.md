# pgdog

[PgDog](https://github.com/pgdogdev/pgdog) 0.1.67 (AGPL-3.0), built from the release tarball with no source patches. Replaces `ghcr.io/pgdogdev/pgdog`.

## Differences from upstream

- **Distroless base.** Uses `gcr.io/distroless/cc-debian13:nonroot` instead of Ubuntu, shipping only the `pgdog` binary and the primary-only-tables plugin (`/usr/lib/libpgdog_primary_only_tables.so`). Removes the shell, `psql`, `tcpdump`, `strace`, and `netcat`; debug via an ephemeral sidecar container.
- **Non-root defaults.** Runs as UID/GID `65532` and supports a read-only root filesystem with all Linux capabilities dropped.
- **Build toolchain.** Compiles with Rust 1.100 (removing upstream's `rust-toolchain.toml`) using upstream's release profile (LTO, `codegen-units=1`, `--cfg tokio_unstable`, without `mold`). Retains symbols and frame pointers for profiling.
- **Runtime contract.** Preserves upstream paths and defaults: `/usr/local/bin/pgdog`, `WORKDIR /pgdog`, `STOPSIGNAL SIGINT`, `RUST_LOG=info`, and no `ENTRYPOINT` (pass flags via `CMD`).

## Usage

- Pass `--config` and `--users` pointing to mounted `pgdog.toml` and `users.toml` files (read-only mounts work).
- Any workflow that previously ran `docker exec` for `psql` or `sh` should use a separate client or sidecar container.

## Security exceptions

None (no `.trivyignore`).
