# syntax=docker/dockerfile:1
# Vaultwarden as one static musl binary (SQLite bundled, mimalloc) plus the web vault, on scratch.
# Built natively: the C dependencies (SQLite, mimalloc, ring, OpenSSL) have no cross sysroot here,
# so the image is amd64-only (see image.yml).
FROM vaultwarden/web-vault:v2026.10.1@sha256:7baaa7d5349742548b6c44e557c1512157b22010cdf314ccc399ffdcacb5eb52 AS vault

FROM rust:1.99.1-alpine@sha256:44819b27be4c97b0e4d7203bd2e02c4820f97700211b6a37fb4c246a2de59383 AS build
ARG VERSION
ENV CARGO_HOME=/cargo OPENSSL_STATIC=1 OPENSSL_NO_VENDOR=1 \
    RUSTFLAGS="-C force-frame-pointers=yes" \
    VW_VERSION=${VERSION}
RUN --mount=type=cache,target=/var/cache/apk \
    apk add musl-dev openssl-dev openssl-libs-static pkgconf
ADD https://github.com/dani-garcia/vaultwarden.git#${VERSION} /src
WORKDIR /src
# Upstream's release profile: opt-level 3, fat LTO, one codegen unit, debuginfo stripped but symbols
# kept for the profiler. (release-micro's opt-level z saves ~2 MB but runs slower.)
RUN --mount=type=cache,target=/cargo/registry --mount=type=cache,target=/cargo/git \
    --mount=type=cache,target=/src/target \
    cargo build --release --locked --features sqlite,enable_mimalloc \
 && install -D target/release/vaultwarden /out/vaultwarden
# Web vault without source maps (devtools only, half its size); /data owned by the runtime user.
COPY --from=vault /web-vault /out/web-vault
RUN find /out/web-vault -name '*.map' -delete \
 && install -d -o 1000 -g 1000 /out/data \
 && echo 'vaultwarden:x:1000:1000::/data:/sbin/nologin' > /out/passwd

FROM scratch
COPY --from=build /out/passwd /etc/passwd
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /out/web-vault /web-vault
COPY --from=build --chown=1000:1000 /out/data /data
COPY --from=build /out/vaultwarden /vaultwarden
# Non-root cannot bind port 80.
ENV ROCKET_PROFILE=release ROCKET_ADDRESS=0.0.0.0 ROCKET_PORT=8080 \
    DATA_FOLDER=/data WEB_VAULT_FOLDER=/web-vault/
USER 1000:1000
VOLUME /data
EXPOSE 8080
ENTRYPOINT ["/vaultwarden"]
