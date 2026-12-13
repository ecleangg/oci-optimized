# vaultwarden

[Vaultwarden](https://github.com/dani-garcia/vaultwarden) 1.37.5 (AGPL-3.0-only), built from source with web vault `v2026.10.1` and published as `ghcr.io/ecleangg/vaultwarden`. No source patches; differences are strictly in the build and runtime.

## Differences from upstream

- **SQLite only.** Compiled with `--features sqlite,enable_mimalloc`, omitting MySQL and PostgreSQL client libraries for a smaller static binary.
- **Single static musl binary on `scratch`.** Ships no shell, package manager, `curl`, or libc to minimize image size and attack surface (`docker exec` into a shell is unavailable).
- **`mimalloc` allocator.** Uses `mimalloc` for lower memory usage than musl's default allocator.
- **Profiling-ready release build.** Uses upstream's release profile (`opt-level = 3`, fat LTO) while preserving frame pointers and symbols for profilers.
- **Stripped web vault sourcemaps.** Removes `*.map` files, halving web vault size.
- **Non-root on port `8080`.** Runs as UID/GID `1000` and listens on port `8080` (`ROCKET_PORT`) instead of privileged port `80`. `linux/amd64` only.

## Usage

- Map your host or proxy port to container port `8080`.
- Mount a volume at `/data` owned by UID `1000` (existing upstream `/data` volumes must be readable and writable by UID `1000`). Vaultwarden refuses to start without persistent storage unless `I_REALLY_WANT_VOLATILE_STORAGE=true` is set.
- **Health check:** Probe `GET /alive` externally; no `HEALTHCHECK` or in-container HTTP tool is included.
- Configure with standard Vaultwarden environment variables, using a SQLite path for `DATABASE_URL`. Moving from an upstream MySQL or PostgreSQL deployment requires migrating data to SQLite first.

## Security exceptions

None (no `.trivyignore`).
