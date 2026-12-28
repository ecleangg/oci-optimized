# syntax=docker/dockerfile:1
# stripe-exporter: our own source (this directory), static musl binary on scratch. Clippy and the tests
# (a fake Stripe on loopback) run in the build, as env-exec's do.
# Built natively for the target platform: aws-lc-sys compiles C, and only linux/amd64 is published.
FROM rust:1.100-alpine3.25@sha256:1906bb6dd3d6de828a5b0707f06fb35c1f1de4e79c3bceb0193df54e7caa6d32 AS build
RUN apk add --no-cache cmake make g++ ca-certificates
# Frame pointers for the eBPF profiler; symbol tables kept (Cargo.toml strips debuginfo only).
ENV RUSTFLAGS="-C force-frame-pointers=yes --remap-path-prefix=/src=." \
    CARGO_TARGET_DIR=/target
WORKDIR /src
COPY Cargo.toml Cargo.lock ./
COPY src src
COPY tests tests
COPY examples examples
RUN --mount=type=cache,target=/usr/local/cargo/registry \
    --mount=type=cache,target=/target \
    cargo test --locked --release \
 && cargo build --release --locked --bin stripe-exporter \
 && install -D /target/release/stripe-exporter /out/stripe-exporter

FROM scratch
# The platform verifier reads the system roots (api.stripe.com is HTTPS).
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /out/stripe-exporter /stripe-exporter
USER 65532:65532
EXPOSE 9190
ENTRYPOINT ["/stripe-exporter"]
