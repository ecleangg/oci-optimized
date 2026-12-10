# syntax=docker/dockerfile:1
# pgdog from source on distroless/cc (glibc: it dlopens plugin .so files). Same contract as the
# upstream image: /usr/local/bin/pgdog, no ENTRYPOINT (callers replace CMD), WORKDIR /pgdog, SIGINT.
# Not shipped, unlike upstream: the Ubuntu base, psql and the debug tools.
#
# Built natively for the target platform (no --platform=$BUILDPLATFORM): pg-internals and aws-lc compile C, and only linux/amd64 is
# published, so cross toolchains would add weight for nothing.
FROM rust:1.100-slim-trixie@sha256:391b75c3f92c9be38199a8c5b93a4e05394f1b33e288aac99f327706f918a578 AS build
ARG VERSION
# libclang for bindgen, cmake for aws-lc-sys, make for jemalloc.
RUN --mount=type=cache,target=/var/cache/apt,sharing=locked \
    --mount=type=cache,target=/var/lib/apt,sharing=locked \
    rm -f /etc/apt/apt.conf.d/docker-clean \
 && apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates gcc g++ libc6-dev make cmake pkg-config clang libclang-dev perl libicu-dev libreadline-dev zlib1g-dev bison flex libssl-dev
# Frame pointers for the eBPF profiler; symbol tables kept (strip debuginfo only). Upstream's own
# release profile already has lto = true and codegen-units = 1.
ENV RUSTFLAGS="--cfg tokio_unstable -C force-frame-pointers=yes --remap-path-prefix=/src=." \
    CARGO_PROFILE_RELEASE_STRIP=debuginfo \
    CARGO_TARGET_DIR=/target \
    GIT_HASH=v${VERSION}
WORKDIR /src
ADD https://github.com/pgdogdev/pgdog/archive/refs/tags/v${VERSION}.tar.gz /pgdog.tgz
RUN --mount=type=cache,target=/usr/local/cargo/registry \
    --mount=type=cache,target=/usr/local/cargo/git \
    --mount=type=cache,target=/target \
    tar -xzf /pgdog.tgz --strip-components=1 && rm -f rust-toolchain.toml \
 && cargo build --release --locked -p pgdog -p pgdog-primary-only-tables \
 && install -D /target/release/pgdog /out/pgdog \
 && install -D /target/release/libpgdog_primary_only_tables.so /out/libpgdog_primary_only_tables.so

FROM gcr.io/distroless/cc-debian13:nonroot@sha256:147226966a55b5d45e282d5c504872f2b0abcc2ef2a3a7eba44f8e175f872bdd
ENV RUST_LOG=info
COPY --from=build /out/pgdog /usr/local/bin/pgdog
COPY --from=build /out/libpgdog_primary_only_tables.so /usr/lib/libpgdog_primary_only_tables.so
WORKDIR /pgdog
USER 65532:65532
STOPSIGNAL SIGINT
CMD ["/usr/local/bin/pgdog"]
