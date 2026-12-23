# syntax=docker/dockerfile:1
# ipmi_exporter from the release source on distroless, with FreeIPMI's ipmi-sensors (the only tool the `ipmi`
# collector needs) and its libraries copied from Debian 13. Upstream's image is Alpine with a shell; the
# difference here is what it runs without one:
#   - FreeIPMI's `ipmimonitoring` is a shell script around ipmi-sensors, so the module file calls ipmi-sensors
#     directly (collector_cmd, ipmi.yml.tmpl).
#   - ipmi_exporter takes the BMC password only inline in its config, so ipmi-start (src/) writes the file to
#     /tmp from the template and the password file, then execs the exporter.
# Runs as 65532 (distroless nonroot). HOME=/tmp: FreeIPMI keeps its sensor cache under $HOME. No capabilities:
# IPMI over LAN is plain UDP to the BMC. The exporter's own /metrics runs the local, in-band collectors, which
# need /dev/ipmi0 and fail here; scrape /ipmi?target=<bmc>&module=sensors.
FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine3.25@sha256:373193bcdbf03ded14f4fce730caddd5fd877bebf719d7829c50a75589e45c8d AS build
ARG VERSION TARGETARCH
ENV CGO_ENABLED=0 GOARCH=$TARGETARCH
ADD https://github.com/prometheus-community/ipmi_exporter/archive/refs/tags/v${VERSION}.tar.gz /src.tgz
WORKDIR /src
RUN tar xzf /src.tgz --strip-components=1
# golang.org/x/net v0.62.0 (upstream's pin) has a HIGH CVE fixed in 0.64.0 (idna and http). Bumped here; drop it
# once upstream's go.mod is past this.
# renovate: datasource=go depName=golang.org/x/net
ARG XNET_VERSION=v0.64.0
# Symbol table kept (-w only) for the eBPF profiler; Go keeps frame pointers by default.
RUN --mount=type=cache,target=/root/.cache/go-build --mount=type=cache,target=/go/pkg/mod \
    go get golang.org/x/net@${XNET_VERSION} \
 && go build -trimpath -buildvcs=false \
      -ldflags "-w -buildid= -X github.com/prometheus/common/version.Version=${VERSION} -X github.com/prometheus/common/version.Branch=HEAD" \
      -o /out/bin/ipmi_exporter .
COPY src/ /start/
RUN --mount=type=cache,target=/root/.cache/go-build --mount=type=cache,target=/go/pkg/mod \
    cd /start && go vet ./... && go test ./... \
 && go build -trimpath -buildvcs=false -ldflags "-w -buildid= -X main.version=${VERSION}" -o /out/bin/ipmi-start .

FROM debian:trixie-slim@sha256:8aa5a7bf5a1955bddbe7d74fcdd0b91ab30e74362a8b73af672b0481b35b44a0 AS freeipmi
# The tool, the libraries it loads that the base image lacks (glibc is there), and FreeIPMI's own config.
RUN apt-get update -qq \
 && DEBIAN_FRONTEND=noninteractive apt-get install -y -qq --no-install-recommends freeipmi-tools \
 && mkdir -p /out/usr/sbin \
 && cp /usr/sbin/ipmi-sensors /out/usr/sbin/ \
 && ldd /usr/sbin/ipmi-sensors | awk '$3 ~ /^\// && $3 !~ /\/(libc|libm)\.so/ {print $3}' \
    | xargs cp --parents -L -t /out \
 && cp -r /etc/freeipmi /out/etc-freeipmi

FROM gcr.io/distroless/base-debian13:nonroot@sha256:90ec1ffea069bc956aefca8e868eaf22db7126950e25fc63913c07a5c518ec75
COPY --from=build /out/bin/ipmi_exporter /bin/ipmi_exporter
COPY --from=build /out/bin/ipmi-start /bin/ipmi-start
COPY --from=freeipmi /out/usr/sbin/ipmi-sensors /usr/sbin/ipmi-sensors
COPY --from=freeipmi /out/lib/ /lib/
COPY --from=freeipmi /out/etc-freeipmi /etc/freeipmi
COPY ipmi.yml.tmpl /etc/ipmi_exporter/ipmi.yml.tmpl
ENV HOME=/tmp
USER 65532:65532
EXPOSE 9290
ENTRYPOINT ["/bin/ipmi-start", "/bin/ipmi_exporter"]
CMD ["--config.file=/tmp/ipmi.yml", "--web.listen-address=:9290"]
