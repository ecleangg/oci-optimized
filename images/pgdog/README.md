# pgdog

[PgDog](https://github.com/pgdogdev/pgdog) 0.1.67 (Postgres pooler, load balancer and sharder, AGPL-3.0), built
from the release tarball. Replaces `ghcr.io/pgdogdev/pgdog`. No patches to the source.

## Differences from upstream

- Distroless `cc-debian13:nonroot` instead of Ubuntu: just the `pgdog` binary and the primary-only-tables plugin.
  No shell, psql, tcpdump, strace or netcat. This removes tools an attacker could use; debug from a sidecar.
- Runs as uid/gid 65532. It was also run read-only, uid 65534, all capabilities dropped in the smoke test.
- Built with Rust 1.100, not the 1.96 in upstream's `rust-toolchain.toml` (that file is removed in the build).
  Release profile is upstream's (LTO, codegen-units=1). Symbols are kept, with frame pointers, for profiling.
  `--cfg tokio_unstable` is set as upstream's `.cargo/config.toml` does; mold is not used.
- Same contract as upstream: `/usr/local/bin/pgdog`, `WORKDIR /pgdog`, stop signal SIGINT, `RUST_LOG=info`, no
  `ENTRYPOINT` (override `CMD` for arguments). No pgdog defaults are changed.
- The plugin is at `/usr/lib/libpgdog_primary_only_tables.so`.

## Using it

- Pass `--config` and `--users` pointing at your mounted `pgdog.toml` and `users.toml` (read-only is fine).
- Anything that execs into the container for `psql` or `sh` needs another container.

## Security exceptions

None (no `.trivyignore`).

## Not determined

- Whether upstream's image sets a different default user or ports; only the build files were compared.
