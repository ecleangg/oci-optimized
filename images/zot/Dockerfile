# syntax=docker/dockerfile:1
# zot from source on scratch, built as upstream's `make binary` does: the full build (sync, search, scrub,
# metrics, lint, ui, mgmt, profile, userprefs, imagetrust, events), CGO off, jsonv2, build info in the
# ldflags. Left out: upstream's -buildmode=pie, which links against the glibc loader a scratch image lacks;
# the binary is static instead. Repacking the upstream image carried its Debian libc and an older Go toolchain and x/net, none of
# which upstream has rebuilt yet. Same paths, entrypoint and command as the upstream image, and the layers
# have no "/" entry, which Proxmox VE's OCI import refuses ("illegal path \"/\" in layer").
FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine3.25@sha256:373193bcdbf03ded14f4fce730caddd5fd877bebf719d7829c50a75589e45c8d AS build
ARG VERSION TARGETARCH
# The commit v${VERSION} points at: the checkout fails if the tag moves. Bump it with the version in image.yml.
ARG ZOT_COMMIT=03c9d02098a5a632d6a022bc4efb631bdf271bd4
# golang.org/x/net v0.63.0 (upstream's pin) has HIGH CVEs fixed in 0.64.0. Bumped here; drop it once upstream's
# go.mod is past this.
# renovate: datasource=go depName=golang.org/x/net
ARG XNET_VERSION=v0.64.0
# The web UI is a prebuilt release of project-zot/zui, embedded from pkg/extensions/build. This is the
# ZUI_VERSION upstream's Makefile pins for this release.
ARG ZUI_VERSION=commit-4496ae6
ARG ZUI_SHA256=8b23ed53887ddd8ac93382861da9d142efd6fc0d864648cd11bcd37035ca599b
ENV CGO_ENABLED=0 GOEXPERIMENT=jsonv2 GOOS=linux GOARCH=$TARGETARCH
ADD --checksum=$ZOT_COMMIT https://github.com/project-zot/zot.git#v${VERSION} /src
ADD --checksum=sha256:$ZUI_SHA256 https://github.com/project-zot/zui/releases/download/${ZUI_VERSION}/zui.tgz /zui.tgz
WORKDIR /src
# Symbol table kept (-w only) for the eBPF profiler; Go keeps frame pointers by default. The tags and
# BinaryType are the Makefile's EXTENSIONS with the ui dependencies merged in.
RUN --mount=type=cache,target=/root/.cache/go-build --mount=type=cache,target=/go/pkg/mod \
    tar xzf /zui.tgz -C pkg/extensions \
 && go get golang.org/x/net@${XNET_VERSION} \
 && go mod tidy \
 && TAGS=events,imagetrust,lint,metrics,mgmt,profile,scrub,search,sync,ui,userprefs \
 && P=zotregistry.dev/zot/v2/pkg/buildinfo \
 && go build -trimpath -buildvcs=false -tags "$TAGS" \
      -ldflags "-w -buildid= -X $P.ReleaseTag=v${VERSION} -X $P.Commit=v${VERSION}-0-g$(echo $ZOT_COMMIT | cut -c1-7) -X $P.BinaryType=-$(echo $TAGS | tr , -) -X $P.GoVersion=$(go env GOVERSION)" \
      -o /out/zot-linux-amd64 ./cmd/zot \
 && mkdir /out/registry && mkdir -m 1777 /out/tmp

FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /out/zot-linux-amd64 /usr/local/bin/zot-linux-amd64
# Proxmox VE's container setup resolves /etc/passwd in the rootfs and refuses to create one without it.
COPY <<EOF /etc/passwd
nonroot:x:65532:65532:nonroot:/var/lib/registry:/sbin/nologin
EOF
COPY <<EOF /etc/group
nonroot:x:65532:
EOF
# Upstream's default config, as its stacker build writes it.
COPY <<EOF /etc/zot/config.json
{
  "storage": {"rootDirectory": "/var/lib/registry"},
  "http": {"address": "0.0.0.0", "port": "5000", "compat": ["docker2s2"]},
  "log": {"level": "debug"},
  "extensions": {
    "search": {"enable": true, "cve": {"updateInterval": "2h"}},
    "ui": {"enable": true},
    "mgmt": {"enable": true}
  }
}
EOF
# An empty directory the default config's storage can be created in by 65532.
COPY --from=build --chown=65532:65532 /out/registry /var/lib/registry
# Scratch space for the CVE scanner (search extension), as upstream's base has.
COPY --from=build --chmod=1777 /out/tmp /tmp
ENV SSL_CERT_FILE=/etc/ssl/certs/ca-certificates.crt
EXPOSE 5000
USER 65532:65532
ENTRYPOINT ["/usr/local/bin/zot-linux-amd64"]
CMD ["serve", "/etc/zot/config.json"]
