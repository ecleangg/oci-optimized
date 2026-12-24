# syntax=docker/dockerfile:1
# calert from source on scratch, started through env-exec so the Google Chat webhook URL can come
# from /run/secrets/app.env (CALERT_PROVIDERS__<NAME>__ENDPOINT): calert reads it only from its config
# or the environment. Same layout as the upstream scratch image: /app/calert.bin, /app/static
# templates (config paths are relative to WORKDIR /app), CA certificates, uid/gid 999.
# Left out: upstream's tzdata copy.
FROM ghcr.io/ecleangg/env-exec:1.0.0-r3@sha256:d9e5432afb0f214b08a59950c8d60c16de60fb787bf5a6e1f4ab8d4341e165b5 AS env-exec

FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine3.25@sha256:373193bcdbf03ded14f4fce730caddd5fd877bebf719d7829c50a75589e45c8d AS build
ARG VERSION TARGETARCH
# golang.org/x/net v0.63.0 (upstream's pin) has a HIGH CVE fixed in 0.64.0. Drop this once upstream's
# go.mod is past it.
# renovate: datasource=go depName=golang.org/x/net
ARG XNET_VERSION=v0.64.0
ENV CGO_ENABLED=0 GOARCH=$TARGETARCH
ADD https://github.com/mr-karan/calert/archive/refs/tags/v${VERSION}.tar.gz /src.tgz
WORKDIR /src
# Symbol table kept (-w only) for the eBPF profiler; Go keeps frame pointers by default.
RUN --mount=type=cache,target=/root/.cache/go-build --mount=type=cache,target=/go/pkg/mod \
    tar xzf /src.tgz --strip-components=1 \
 && go get golang.org/x/net@${XNET_VERSION} \
 && go build -trimpath -buildvcs=false \
      -ldflags "-w -buildid= -X 'main.buildString=v${VERSION}'" \
      -o /out/calert.bin ./cmd/ \
 && mkdir -p /out/app && cp -r static config.sample.toml /out/app/

FROM scratch
COPY --from=env-exec /env-exec /env-exec
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /out/calert.bin /app/calert.bin
COPY --from=build /out/app/static /app/static
COPY --from=build /out/app/config.sample.toml /app/config.sample.toml
WORKDIR /app
# 999 as upstream (deployments assume it); numeric, so no passwd entry is needed.
USER 999:999
EXPOSE 6000
ENTRYPOINT ["/env-exec", "/app/calert.bin"]
CMD ["--config", "/app/config.toml"]
