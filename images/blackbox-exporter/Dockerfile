# syntax=docker/dockerfile:1
# blackbox_exporter from the release source on scratch. Same layout as the upstream image:
# /bin/blackbox_exporter, /etc/blackbox_exporter/config.yml (upstream's blackbox.yml), port 9115.
# Runs as 65534 (nobody) with no capabilities. ICMP probes work unprivileged, over the kernel's
# datagram ICMP sockets, when the host's net.ipv4.ping_group_range includes the gid (raw sockets
# would need CAP_NET_RAW). CA certificates are needed for HTTPS probes.
FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine3.25@sha256:373193bcdbf03ded14f4fce730caddd5fd877bebf719d7829c50a75589e45c8d AS build
ARG VERSION TARGETARCH
# golang.org/x/net v0.63.0 (upstream's pin) has HIGH CVEs fixed in 0.64.0 (idna and http). Bumped
# here; drop it once upstream's go.mod is past this.
# renovate: datasource=go depName=golang.org/x/net
ARG XNET_VERSION=v0.64.0
ENV CGO_ENABLED=0 GOARCH=$TARGETARCH
ADD https://github.com/prometheus/blackbox_exporter/archive/refs/tags/v${VERSION}.tar.gz /src.tgz
WORKDIR /src
RUN tar xzf /src.tgz --strip-components=1
# Symbol table kept (-w only) for the eBPF profiler; Go keeps frame pointers by default.
RUN --mount=type=cache,target=/root/.cache/go-build --mount=type=cache,target=/go/pkg/mod \
    go get golang.org/x/net@${XNET_VERSION} \
 && go build -trimpath -buildvcs=false -tags netgo \
      -ldflags "-w -buildid= -X github.com/prometheus/common/version.Version=${VERSION} -X github.com/prometheus/common/version.Revision=v${VERSION}" \
      -o /out/bin/blackbox_exporter . \
 && mkdir -p /out/etc/blackbox_exporter \
 && cp blackbox.yml /out/etc/blackbox_exporter/config.yml

FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /out/bin/blackbox_exporter /bin/blackbox_exporter
COPY --from=build /out/etc/blackbox_exporter/config.yml /etc/blackbox_exporter/config.yml
USER 65534:65534
EXPOSE 9115
ENTRYPOINT ["/bin/blackbox_exporter"]
CMD ["--config.file=/etc/blackbox_exporter/config.yml"]
