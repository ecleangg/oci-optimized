# syntax=docker/dockerfile:1
# Alertmanager and amtool from the release source on scratch. Same layout as the upstream image:
# /bin/alertmanager, /bin/amtool, /etc/alertmanager/alertmanager.yml (upstream's examples/ha sample),
# WORKDIR and data dir /alertmanager, user 65534 (nobody) which deployments mount the data dir for.
# Secrets come from the *_file settings, so no env-exec. CA certificates are needed for TLS notifiers.
# The web UIs (Elm and Mantine) are embedded from ui/app/dist, which the tarball lacks: built here as
# upstream does (npm ci, vite build), on the target platform (amd64 only) as the Elm compiler has no
# arm64 binary. The generated Go, Elm and TypeScript sources are committed.
FROM node:24-trixie-slim@sha256:dba4ec110a0d6a2f5c030319586a231e634325e344b80577e25f9cbf303aa6f7 AS ui
ARG VERSION
ADD https://github.com/prometheus/alertmanager/archive/refs/tags/v${VERSION}.tar.gz /src.tgz
WORKDIR /src
# The Elm compiler fetches its packages over TLS and needs the system CA bundle.
RUN --mount=type=cache,target=/var/cache/apt,sharing=locked --mount=type=cache,target=/var/lib/apt,sharing=locked \
    apt-get update -qq && apt-get install -y -qq --no-install-recommends ca-certificates
RUN --mount=type=cache,target=/root/.npm \
    tar xzf /src.tgz --strip-components=1 \
 && (cd ui/app && npm ci --no-audit --no-fund && npm run build) \
 && (cd ui/mantine-ui && npm ci --no-audit --no-fund && npm run build)

FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine3.25@sha256:373193bcdbf03ded14f4fce730caddd5fd877bebf719d7829c50a75589e45c8d AS build
ARG VERSION TARGETARCH
# golang.org/x/net v0.61.0 (upstream's pin) has HIGH CVEs fixed in 0.62.0 (html) and 0.64.0 (idna and
# http). Bumped here; drop it once upstream's go.mod is past this.
# renovate: datasource=go depName=golang.org/x/net
ARG XNET_VERSION=v0.64.0
ENV CGO_ENABLED=0 GOARCH=$TARGETARCH
ADD https://github.com/prometheus/alertmanager/archive/refs/tags/v${VERSION}.tar.gz /src.tgz
WORKDIR /src
RUN tar xzf /src.tgz --strip-components=1
COPY --from=ui /src/ui/app/dist ui/app/dist
# Symbol table kept (-w only) for the eBPF profiler; Go keeps frame pointers by default.
RUN --mount=type=cache,target=/root/.cache/go-build --mount=type=cache,target=/go/pkg/mod \
    go get golang.org/x/net@${XNET_VERSION} \
 && go build -trimpath -buildvcs=false -tags netgo \
      -ldflags "-w -buildid= -X github.com/prometheus/common/version.Version=${VERSION}" \
      -o /out/bin/ ./cmd/alertmanager ./cmd/amtool \
 && mkdir -p /out/data /out/etc/alertmanager \
 && cp examples/ha/alertmanager.yml /out/etc/alertmanager/

FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /out/bin/alertmanager /bin/alertmanager
COPY --from=build /out/bin/amtool /bin/amtool
COPY --from=build /out/etc/alertmanager/alertmanager.yml /etc/alertmanager/alertmanager.yml
COPY --from=build --chown=65534:65534 /out/data /alertmanager
WORKDIR /alertmanager
# 65534 as upstream (data volumes are owned by it); numeric, so no passwd entry is needed.
USER 65534:65534
EXPOSE 9093
VOLUME ["/alertmanager"]
ENTRYPOINT ["/bin/alertmanager"]
CMD ["--config.file=/etc/alertmanager/alertmanager.yml", "--storage.path=/alertmanager"]
