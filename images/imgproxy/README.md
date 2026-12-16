# imgproxy

[imgproxy](https://github.com/imgproxy/imgproxy) v4.0.27 (MIT), repacked from `ghcr.io/imgproxy/imgproxy` onto `gcr.io/distroless/cc-debian13` and published as `ghcr.io/ecleangg/imgproxy`. The Go binary and `libvips` are unmodified from upstream, so all supported image formats (including AVIF, JXL, SVG, and HEIC) remain identical.

## Differences from upstream

- **Distroless base.** Drops the Ubuntu base, shell, and bash entrypoint script to reduce image size and attack surface. Starts `imgproxy` through [`env-exec`](../env-exec), so secrets can come from a file (see Usage).
- **Preloaded jemalloc.** Sets `LD_PRELOAD` for jemalloc directly (replacing upstream's `IMGPROXY_MALLOC=jemalloc` entrypoint logic), along with `MALLOC_ARENA_MAX=2`, `VIPS_VECTOR=167772160`, and `VIPS_WARNING=0`.
- **Minimal library closure.** Copies only shared libraries resolved via `ldd`, excluding development symlinks, docs, SBOM/NOTICE files, the AWS Lambda adapter, and `tcmalloc`.
- **Minimal fonts.** Ships only DejaVu Sans, DejaVu Sans Bold, and fontconfig rules. Rendering text (such as SVGs) with other fonts is unsupported.
- **Non-root and platform.** Runs as UID/GID `65532` (distroless `nonroot`) on port `8080`, `linux/amd64` only.
- **Stripped binary.** Reuses the upstream stripped binary, so profilers will not see symbols.

## Usage

- Configure with standard `IMGPROXY_*` environment variables. Do not set `IMGPROXY_MALLOC`; jemalloc is already preloaded and the bash entrypoint is absent.
- **Health check:** Run `imgproxy health` (e.g., `HEALTHCHECK CMD ["imgproxy", "health"]`) or probe `GET /health` externally. Neither `curl` nor `wget` is installed.
- **Secrets from a file.** `env-exec` reads `/run/secrets/app.env` (override with `ENV_EXEC_FILE`), `KEY=VALUE` lines such as `IMGPROXY_KEY=<hex>` and `IMGPROXY_SALT=<hex>`, into the environment before `imgproxy` starts; its values win over container env. A missing file is fine unless `ENV_EXEC_REQUIRED=1`.
- Ensure any local files read by imgproxy are readable by UID `65532`.

## Security exceptions

None (no `.trivyignore`).
