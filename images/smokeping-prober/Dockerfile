# syntax=docker/dockerfile:1
# smokeping_prober from the release source on scratch. Same layout as the upstream image:
# /bin/smokeping_prober, EXPOSE 9374, user 65534 (nobody). No capabilities: ICMP runs through unprivileged
# datagram sockets, so the container needs net.ipv4.ping_group_range to include gid 65534 (docker run
# --sysctl net.ipv4.ping_group_range="0 2147483647"). The binary defaults to --privileged (raw sockets) and,
# in config-file mode, forces raw sockets for protocol: icmp; targets must use protocol: udp (unprivileged ICMP).
# Hosts as arguments work with the default --no-privileged below; override CMD to pass them.
FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine3.25@sha256:373193bcdbf03ded14f4fce730caddd5fd877bebf719d7829c50a75589e45c8d AS build
ARG VERSION TARGETARCH
# golang.org/x/net v0.55.0 (upstream's pin) has HIGH CVEs fixed in 0.62.0 (html) and 0.64.0 (idna and
# http). Bumped here; drop it once upstream's go.mod is past this.
# renovate: datasource=go depName=golang.org/x/net
ARG XNET_VERSION=v0.64.0
ENV CGO_ENABLED=0 GOARCH=$TARGETARCH
ADD https://github.com/SuperQ/smokeping_prober/archive/refs/tags/v${VERSION}.tar.gz /src.tgz
WORKDIR /src
RUN tar xzf /src.tgz --strip-components=1
# Symbol table kept (-w only) for the eBPF profiler; Go keeps frame pointers by default.
RUN --mount=type=cache,target=/root/.cache/go-build --mount=type=cache,target=/go/pkg/mod \
    go get golang.org/x/net@${XNET_VERSION} \
 && go build -trimpath -buildvcs=false -tags netgo \
      -ldflags "-w -buildid= -X github.com/prometheus/common/version.Version=${VERSION} -X github.com/prometheus/common/version.Branch=HEAD" \
      -o /out/bin/smokeping_prober .

FROM scratch
COPY --from=build /out/bin/smokeping_prober /bin/smokeping_prober
COPY config.yml /etc/smokeping_prober/config.yml
# 65534 as upstream; numeric, so no passwd entry is needed.
USER 65534:65534
EXPOSE 9374
ENTRYPOINT ["/bin/smokeping_prober"]
CMD ["--config.file=/etc/smokeping_prober/config.yml", "--no-privileged"]
