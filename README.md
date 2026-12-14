# oci-optimized

Lean, hardened OCI images built from upstream sources and published to `ghcr.io/ecleangg/<name>`.

## Repository layout

```text
images/<name>/
  Dockerfile      Multi-stage build; every base image pinned by digest
  image.yml       Version, metadata, smoke test, and gate settings
  .trivyignore    Optional; every CVE entry requires a comment explaining why
  patches/        Optional; minimal patches on upstream, each with a header explaining why
  test/smoke.sh   Optional; custom smoke test (receives IMAGE_REF), run before the generic check
  README.md       Required when an image patches upstream or changes runtime behavior
scripts/          images.sh (build matrix), meta.sh (image.yml -> build settings), smoke.sh (test & gate)
```

## `image.yml` schema

```yaml
description: One-line summary
source: https://github.com/dani-garcia/vaultwarden   # upstream source (also set as an image label)
licence: AGPL-3.0-only                               # upstream license, SPDX
# renovate: datasource=github-releases depName=dani-garcia/vaultwarden
version: 1.35.4        # upstream version; Renovate bumps it; passed to Dockerfile as ARG VERSION
revision: 1            # recipe revision; bump when changing the Dockerfile without a version bump
compare: vaultwarden/server:{version}-alpine   # upstream image for gate comparison; omit if none
compare-port: 80       # optional; set when upstream listens on a different port
gate: enforce          # enforce (default) or report
visibility: public     # ghcr.io package visibility: public (default) or private
build-args: {}         # extra build arguments (never secrets)
platforms: [linux/amd64]  # optional; only linux/amd64 is supported
smoke:
  port: 8080           # container port probed over HTTP; omit for non-HTTP images
  path: /alive         # must return HTTP 2xx or 3xx
  timeout: 90          # seconds to wait for readiness
  env: {}              # environment variables for smoke and compare runs
  args: []             # arguments appended after the image reference
  settle: 10           # without a port: seconds the container must stay running
  oneshot: false       # true: container must exit 0
```

Release merges publish `<version>-r<revision>`, `<version>`, and `latest` tags via GitHub Releases. Non-release merges to `main` publish `sha-<short>` and a moving `main` tag. Pin images by digest in production.

## Image standards

- **Base images:** Use `scratch` or `gcr.io/distroless/static-debian13` for static Go/Rust; `gcr.io/distroless/cc-debian13` for glibc or `dlopen`; `gcr.io/distroless/python3-debian13` with a venv for Python; `bun build --compile --target=bun-linux-x64-musl` on Alpine with `libstdc++` (or `oven/bun:distroless` when native addons cannot embed) for Bun; and `node:<lts>-alpine` for Node fallbacks. Never use musl for PostgreSQL, imgproxy, Paperless-ngx, or Gotenberg.
- **Runtime user:** Run as a non-root numeric UID/GID with no setuid binaries. Omit package managers, shells, and `curl` from the final stage unless the application requires them (document why in the Dockerfile).
- **Profiling symbols:** Keep symbol tables (`strip --strip-debug`, Rust `strip = "debuginfo"`) and frame pointers (`-C force-frame-pointers=yes`, `-fno-omit-frame-pointer`) for eBPF profiling.
- **Secrets:** Applications that do not support `*_FILE` variables run under [`env-exec`](images/env-exec): `COPY --from=ghcr.io/ecleangg/env-exec:<tag>@<digest> /env-exec /env-exec` and `ENTRYPOINT ["/env-exec", "<app>"]`. It loads `ENV_EXEC_FILE` (default `/run/secrets/app.env`).
- **Repacks:** Images that repack files from an upstream image must use a literal `FROM <image>:<tag>@<digest> AS upstream` stage so Renovate updates the tag and digest together. `image.yml` tracks the same image with `# renovate: datasource=docker depName=<image>`. Both land in one Renovate PR, and `meta.sh` fails if they disagree. Do not use `${VERSION}` in `FROM`.
- **Health checks:** Check health externally through your orchestrator or load balancer; omit `HEALTHCHECK` unless the image needs one.
- **Build hygiene:** Run builder stages on `--platform=$BUILDPLATFORM` when cross-compiling works. Use `RUN --mount=type=cache` for package and compiler caches. Strip package indexes and docs from copied stages, and keep one `COPY` per final artifact. Keep scripts free of forks in loops (one `yq -o=shell` read per file, `$EPOCHREALTIME` for timing). Only enable microarchitecture targets (`GOAMD64=v3`, `-march=x86-64-v3`) for compute-heavy images when the smoke test proves the runner executes them.
- **Reproducibility:** Pass `SOURCE_DATE_EPOCH` and rewrite layer timestamps.
- **Bun fallbacks:** Keep a working Node fallback stage (`--target node`) for Bun builds.

## Optimization checklist

Every PR that adds or updates an image should verify these six areas:

1. **Contents:** Pick the smallest viable base (`scratch`, distroless static, distroless cc/base, then Alpine/slim) containing only what the application executes or reads. Audit the filesystem (`docker export`, `dive`) and drop docs, man pages, locales, headers, static libraries, pkgconfig files, caches, tests, sourcemaps, type declarations, dev dependencies, unused native modules, and libraries outside the binary's `ldd` closure.
2. **Speed:** Build releases with LTO, use a tuned allocator where it helps (`mimalloc`, `jemalloc`), precompile bytecode/opcache/CDS archives, and move startup work into the build.
3. **Memory:** Set low idle defaults (worker counts, thread pools, GC/heap flags, malloc arenas) and document each setting.
4. **Attack surface:** Run as a non-root numeric UID with no shell, package manager, `curl`, or setuid binaries unless a comment explains why they are needed.
5. **Build files:** Minimize layers, use cache mounts, pin every base by digest, remove redundant steps, and keep scripts `shellcheck`-clean without forks in loops.
6. **Measurements:** Compare size, time to ready, and idle memory against upstream in the smoke summary. Fix or explain any regression in the PR.

## CI gate

CI builds every changed image once, scans it with the shared `ecleangg/.github` `trivy-image` action (failing on `HIGH` or `CRITICAL` findings), and loads the exact build into `scripts/smoke.sh`. The smoke test starts the image, waits for readiness, and compares size, time to ready, and idle memory against `compare`. The image must beat upstream on at least one metric unless `gate: report` is set.

## Publishing

- **`publish.yml`** publishes images changed on `main`, images passed to a manual dispatch, and (every 3 hours) any image missing its release tag to catch merges created with the workflow token.
  - A merge touching `images/<name>` that bumps `version` or `revision` in `image.yml` creates a release: it tags `<name>/v<version>-r<revision>` and opens a draft GitHub Release (one per image, with PR notes), publishes the image with version tags, and then publishes the release. If publishing fails, the draft and tag remain for a rerun.
  - Merges that do not bump `version` or `revision`, as well as manual dispatches, publish only `sha-<short>` and `main`.
  - Pull requests never publish.
- **`rebuild.yml`** runs weekly. For any image whose base images changed since its last release, or whose released image has fixable `HIGH`/`CRITICAL` CVEs, it opens a `fix(<name>): rebuild for base/security updates` PR bumping `revision`, lists the findings, dispatches CI on the branch, and merges once green.
- **`image-publish.yml`** calls the shared `ecleangg/.github` image-publish workflow. It builds once, pushes an untagged digest with SLSA v1 provenance and an SBOM, scans and smoke-tests that digest, applies tags via a registry-side copy only if both pass, and signs keylessly with Cosign. Failed checks leave an untagged digest with no tags.

Publishing rebuilds on `main` rather than reusing a PR build because `main` cannot read PR layer caches, and registry pushes attach attestations that a tarball cannot carry.

Verify any published digest with Cosign:

```sh
cosign verify ghcr.io/ecleangg/<name>@<digest> \
  --certificate-identity-regexp '^https://github\.com/ecleangg/\.github/\.github/workflows/image-publish\.yml@' \
  --certificate-github-workflow-repository ecleangg/oci-optimized \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

**SLSA level.** Target: [SLSA Build L3](https://slsa.dev/spec/v1.1/levels#build-l3). Today: **Build L2**. The images are built on GitHub-hosted ephemeral runners by the shared reusable workflow, with BuildKit SLSA v1 provenance covered by the keyless Cosign signature over the index. The L3 gap: the `publish` job holds `id-token: write` and also runs this repository's `smoke` script, so tenant code could reach the signing identity. Signing has to move to a job that runs no code from this repository (`ecleangg/.github` image-publish).

**OpenSSF Scorecard** (`scorecard.yml`) runs on every push to `main` and weekly. Its results appear in code scanning only and are not published to the OpenSSF API.

New packages on `ghcr.io` start private; set package visibility to public once in GitHub package settings.

## License

The Dockerfiles, scripts, and patches in this repository are licensed under AGPL-3.0. Each image bundles upstream software under its own license (`org.opencontainers.image.licenses`), with upstream source linked in the `io.eclean.upstream.source` label.
