# oci-optimized

Size-, startup- and security-optimized OCI images for the software eclean runs, built from upstream
sources and published to `ghcr.io/ecleangg/<name>`.

## Layout

```
images/<name>/
  Dockerfile      the build; every base pinned by digest
  image.yml       version, metadata, smoke test and gate settings (below)
  .trivyignore    optional; every entry needs a reason in a comment
  patches/        optional; small patches on top of upstream, each with a header saying why
  test/smoke.sh   optional; extra smoke test (gets IMAGE_REF), run before the generic one
  README.md       required when the image patches upstream or changes its behaviour: what differs and why
scripts/          images.sh (which images to build), meta.sh (image.yml → build settings), smoke.sh
```

## image.yml

```yaml
description: One line
source: https://github.com/dani-garcia/vaultwarden   # upstream source (also an image label)
licence: AGPL-3.0-only                               # upstream licence, SPDX
# renovate: datasource=github-releases depName=dani-garcia/vaultwarden
version: 1.35.4        # upstream version; Renovate bumps it; the Dockerfile gets it as ARG VERSION
revision: 1            # recipe revision: raise it when the Dockerfile changes without a version bump
compare: vaultwarden/server:{version}-alpine   # upstream image the gate compares with; omit if none
compare-port: 80       # optional; when upstream listens elsewhere
gate: enforce          # enforce (default) or report
visibility: public    # package visibility on ghcr.io: public (default) or private
build-args: {}         # extra build arguments (no secrets)
platforms: [linux/amd64]  # optional; the only platform built, anything else fails
smoke:
  port: 8080           # container port probed over HTTP; omit for a non-HTTP image
  path: /alive         # must answer 2xx/3xx
  timeout: 90          # seconds to become ready
  env: {}              # environment for the smoke run (and the compare run)
  args: []             # arguments after the image
  settle: 10           # without a port: seconds the container must keep running
  oneshot: false       # true: the container must exit 0
```

Published tags: `<version>-r<revision>`, `<version>` and `latest`, only from the image's GitHub release
(below). Every other merge to `main` publishes `sha-<short>` and a moving `main`. Production pins the
digest.

## Rules for every image

- **Base:** static Go/Rust → `scratch` or `gcr.io/distroless/static-debian13`; glibc or `dlopen` →
  `gcr.io/distroless/cc-debian13`; Python → `gcr.io/distroless/python3-debian13` with a venv;
  Bun → `bun build --compile --target=bun-linux-x64-musl` on Alpine with libstdc++, or
  `oven/bun:distroless` when native addons will not embed; Node fallback → `node:<lts>-alpine`.
  Never musl for postgres, imgproxy, paperless or gotenberg.
- **Runtime user:** non-root numeric uid/gid; no setuid binaries; no package manager, shell or curl
  in the final stage unless the app needs them (say why in the Dockerfile).
- **Debuggability:** keep symbol tables (`strip --strip-debug`, Rust `strip = "debuginfo"`) and
  frame pointers (`-C force-frame-pointers=yes`, `-fno-omit-frame-pointer`) for the eBPF profiler.
- **Secrets:** apps that cannot read `*_FILE` variables start through
  [`env-exec`](images/env-exec): `COPY --from=ghcr.io/ecleangg/env-exec:<tag>@<digest> /env-exec /env-exec`
  and `ENTRYPOINT ["/env-exec", "<app>"]`. It reads `ENV_EXEC_FILE` (default `/run/secrets/app.env`).
- **Repacks** (an upstream image's files on a leaner base): the upstream stage is a literal
  `FROM <image>:<tag>@<digest> AS upstream` (Renovate updates tag and digest together), and
  image.yml tracks the same image with `# renovate: datasource=docker depName=<image>`; both land in
  the image's one Renovate PR, and `meta.sh` fails when they disagree. No `${VERSION}` in `FROM`.
- **Health:** checked from outside (HAProxy, the deploy role); no `HEALTHCHECK` needed.
- **Lean build files:** builder stages on `--platform=$BUILDPLATFORM` cross-compiling where the
  toolchain can; `RUN --mount=type=cache` for package and compiler caches; no package index or
  docs left in any stage that is copied from; one `COPY` per final artifact. Scripts avoid forks in
  loops (one `yq -o=shell` read per file, `$EPOCHREALTIME` for timing). Microarchitecture levels
  (`GOAMD64=v3`, `-march=x86-64-v3`) only for compute-heavy images, and only when the smoke test
  proves the runner executes them.
- **Reproducible:** `SOURCE_DATE_EPOCH` is passed in and layer timestamps are rewritten.
- **Bun builds** keep a working Node fallback stage (`--target node`) selectable in production.

## Optimization checklist

Every image is optimized to the bone. Each PR that adds or changes an image states how it meets these:

1. **Contents:** the smallest viable base (scratch, then distroless static, distroless cc/base, then
   Alpine/slim), holding only what the app executes or reads. Audit the filesystem (`docker export`,
   dive) and drop docs, man pages, locales, headers, static libraries, pkgconfig, caches, tests,
   source maps, type declarations, dev dependencies, other-platform native modules and any library
   outside the binary's `ldd` closure.
2. **Speed:** release builds with LTO, a better allocator where it helps (mimalloc, jemalloc),
   precompiled bytecode / opcache / CDS archives, and no work at start-up that the build can do.
3. **Memory:** low idle defaults (worker counts, thread pools, GC and heap flags, malloc arenas),
   documented where they are set.
4. **Surface:** non-root numeric uid; no shell, package manager, curl or setuid binaries unless a
   comment says why the app needs them.
5. **Build files:** few layers, cache mounts, digest-pinned bases, nothing redundant; scripts
   shellcheck-clean and fork-free in loops.
6. **Measured:** size, seconds to ready and idle memory against upstream (the smoke summary). A
   metric worse than upstream is fixed or explained in the PR.

## Gate

CI builds every changed image once, scans that build with the shared `ecleangg/.github`
`trivy-image` action (HIGH/CRITICAL fail), and loads the same build for `scripts/smoke.sh`, which
starts it, waits for it to answer, and measures size,
seconds to ready and idle memory against the `compare` image. The image has to be better on at least
one of the three (`gate: report` to only report). Before production use, an image also soaks 48 h in
`stg` (infra plan §5).

## Publishing

`publish.yml` publishes the images a merge to `main` changed, the images named in a manual run, and
(every three hours) any image whose release does not exist yet: a merge made with the workflow token
starts no workflow, and this catches it up. A merge that changes `images/<name>` and moves `version` or
`revision` in its `image.yml` is that image's release: the tag `<name>/v<version>-r<revision>` and a
draft GitHub release (one per image in the merge, notes from the pull request) are made first, the image
is published with the version tags, and only then is the release published (a failed publish leaves the
draft and the tag for a rerun). A merge that moves neither, and a manual run, publish `sha-<short>` and
`main` only. Pull requests publish nothing.

`rebuild.yml` runs weekly: for each image whose base images changed since its release, or whose released
image has HIGH or CRITICAL findings with a fixed version, it opens one pull request
`fix(<name>): rebuild for base/security updates` bumping `revision`, lists the findings, dispatches CI on the
branch (a pull request opened with the workflow token starts none) and merges it when that run is green.
That merge is the release. It uses the workflow token only.

`image-publish.yml` calls the org's shared
`ecleangg/.github` image-publish workflow, which builds once and
pushes the image by digest, untagged, with SLSA v1 provenance and an SBOM; scans and smoke-tests that
digest; only if both pass adds its tags to it (a registry-side
copy, same digest); and signs keylessly. A failed scan or smoke test leaves an untagged digest and no
tags. Publishing builds again instead of reusing the pull request's build because `main` cannot read a
pull request's layer cache, and a build for the registry carries attestations that a tarball cannot:

```sh
cosign verify ghcr.io/ecleangg/<name>@<digest> \
  --certificate-identity-regexp '^https://github\.com/ecleangg/\.github/\.github/workflows/image-publish\.yml@' \
  --certificate-github-workflow-repository ecleangg/oci-optimized \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

A new package on ghcr.io starts private: make it public in the package settings once.

## Licence

The Dockerfiles, scripts and patches are AGPL-3.0. Each image contains upstream software under its
own licence (`org.opencontainers.image.licenses`); its source is linked from the image's
`io.eclean.upstream.source` label.
