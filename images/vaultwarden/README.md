# vaultwarden

[Vaultwarden](https://github.com/dani-garcia/vaultwarden) 1.37.5 (AGPL-3.0-only), built from source with the web vault v2026.10.1, published as `ghcr.io/ecleangg/vaultwarden`. No source patches; the differences are in the build and the runtime.

## Differences from upstream

- **SQLite only.** Built with `--features sqlite,enable_mimalloc`: no MySQL or PostgreSQL support. Why: smaller static binary with no database client libraries.
- **One static musl binary on `scratch`.** No shell, package manager, curl or libc. Why: smaller image and attack surface. You cannot `docker exec` into a shell.
- **mimalloc** is the allocator. Why: lower memory use than musl's default allocator.
- **Release profile as upstream** (opt-level 3, fat LTO), with frame pointers and symbols kept so profilers can read stacks.
- **Web vault without source maps** (`*.map` removed). Why: they are for browser devtools only and halve its size.
- **Runs as uid/gid 1000** and listens on **port 8080** (`ROCKET_PORT`), not 80, because a non-root user cannot bind port 80.
- **linux/amd64 only.**

## Using it

- Map your host port to container port 8080.
- Mount a volume at `/data` (owned by uid 1000). Vaultwarden refuses to start without a volume unless `I_REALLY_WANT_VOLATILE_STORAGE=true` is set; our smoke test sets it.
- Health endpoint is `/alive`. The image has no `HEALTHCHECK` and no tool to run one inside the container, so check it from outside (reverse proxy, orchestrator).
- Configuration is by Vaultwarden's normal environment variables. Set `DATABASE_URL` only to a SQLite path.
- Moving from an upstream image with a MySQL/PostgreSQL database is not possible without migrating to SQLite first.
- Existing `/data` from upstream needs to be readable by uid 1000.

## Security exceptions

None (no `.trivyignore`).

## Not determined

Whether upstream's image runs as root by default (not shown in this repo).
