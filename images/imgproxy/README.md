# imgproxy

[imgproxy](https://github.com/imgproxy/imgproxy) v4.0.27 (MIT), repacked from the official `ghcr.io/imgproxy/imgproxy` image onto `gcr.io/distroless/cc-debian13`, published as `ghcr.io/ecleangg/imgproxy`. The Go binary and its libvips are upstream's, unmodified, so the supported formats (including AVIF, JXL, SVG, HEIC) are the same.

## Differences from upstream

- **No shell, bash, entrypoint script or Ubuntu base.** Why: smaller image and attack surface. `imgproxy` is the entrypoint.
- **jemalloc is preloaded** through `LD_PRELOAD`. Upstream enables it with `IMGPROXY_MALLOC=jemalloc` in its bash entrypoint, which this image does not have. Also set: `MALLOC_ARENA_MAX=2`, `VIPS_VECTOR=167772160`, `VIPS_WARNING=0`.
- **Only the libraries the binary loads** (found with `ldd`) are copied; development symlinks, docs, SBOM and NOTICE files are left out. Also left out: the AWS Lambda adapter and tcmalloc.
- **Fonts:** only DejaVu Sans and Sans Bold, plus the fontconfig configuration. If you render text (for example in SVG) with other fonts, they are not available.
- **Runs as uid/gid 65532** (distroless `nonroot`); listens on 8080 as upstream.
- The binary is the upstream one and is already stripped, so profilers get no symbols.
- **linux/amd64 only.**

## Using it

- Configure with the usual `IMGPROXY_*` variables. Do not set `IMGPROXY_MALLOC`; it has no effect here because jemalloc is already preloaded.
- Healthcheck: `imgproxy health` works as the command, for example `HEALTHCHECK CMD ["imgproxy", "health"]`. Curl- or wget-based checks will not work (neither is in the image). `/health` answers over HTTP.
- Local files read by imgproxy must be readable by uid 65532.

## Security exceptions

None (no `.trivyignore`).

## Not determined

Whether other upstream entrypoint behaviour (beyond jemalloc selection) is relied on by your setup; only the Dockerfile comments were available.
