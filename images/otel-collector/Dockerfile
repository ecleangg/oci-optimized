# syntax=docker/dockerfile:1
# OpenTelemetry Collector from the OpenTelemetry Collector Builder (ocb) with only the components in
# manifest.yaml, instead of upstream's contrib distribution with every component. Static binary on
# scratch with CA certificates, uid/gid 10001 and /etc/otelcol/config.yaml as the default config.
# The binary is /otelcol; deployments are expected to set `command:` themselves.
FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine3.25@sha256:373193bcdbf03ded14f4fce730caddd5fd877bebf719d7829c50a75589e45c8d AS build
ARG VERSION TARGETARCH
ENV CGO_ENABLED=0
# ocb has the same version as the collector it builds; installed for the build platform.
RUN --mount=type=cache,target=/root/.cache/go-build --mount=type=cache,target=/go/pkg/mod \
    go install go.opentelemetry.io/collector/cmd/builder@v${VERSION}
COPY manifest.yaml /build/manifest.yaml
WORKDIR /build
# ocb strips symbols by default (-s -w); symbol table kept (-w only) for the eBPF profiler, Go keeps
# frame pointers by default.
RUN --mount=type=cache,target=/root/.cache/go-build --mount=type=cache,target=/go/pkg/mod \
    GOARCH=$TARGETARCH builder --config=manifest.yaml --ldflags="-w -buildid=" \
 && mkdir -p /out && cp out/otelcol /out/otelcol

FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /out/otelcol /otelcol
COPY config.yaml /etc/otelcol/config.yaml
# 10001 as upstream (deployments assume it); numeric, so no passwd entry is needed.
USER 10001:10001
EXPOSE 4317 4318 13133
ENTRYPOINT ["/otelcol"]
CMD ["--config", "/etc/otelcol/config.yaml"]
