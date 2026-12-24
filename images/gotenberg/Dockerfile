# syntax=docker/dockerfile:1
# Gotenberg with Chromium and LibreOffice (writer, calc, impress), the full variant. Debian
# trixie slim, never musl: Chromium and LibreOffice are glibc builds. Upstream's image also ships
# draw, math, 50 hyphenation packs, CJK and every Noto script, plus apt state in the layers.

# The Go binary and lok, built or fetched on the build host. Static, so no libc matters here.
FROM --platform=$BUILDPLATFORM golang:1.27-alpine@sha256:cf2fc05a29c7c40e7e14c6528ed5ca016d2b82daa1104c8004d9679589c7ed4d AS go
ARG VERSION TARGETARCH
# renovate: datasource=github-releases depName=gotenberg/lok
ARG LOK_VERSION=v0.0.11
# golang.org/x/net v0.63.0 (upstream's pin) has a HIGH CVE fixed in 0.64.0. Drop this once upstream's
# go.mod is past it.
# renovate: datasource=go depName=golang.org/x/net
ARG XNET_VERSION=v0.64.0
ENV CGO_ENABLED=0 GOARCH=$TARGETARCH
ADD https://github.com/gotenberg/gotenberg/archive/refs/tags/v${VERSION}.tar.gz /src.tgz
ADD https://github.com/gotenberg/lok/releases/download/${LOK_VERSION}/lok_${LOK_VERSION#v}_linux_${TARGETARCH}.tar.gz /lok.tgz
ADD https://github.com/gotenberg/lok/releases/download/${LOK_VERSION}/checksums.txt /lok.sha
WORKDIR /src
RUN --mount=type=cache,target=/root/.cache/go-build --mount=type=cache,target=/go/pkg/mod \
    tar xzf /src.tgz --strip-components=1 \
 && go get golang.org/x/net@${XNET_VERSION} \
 && go build -trimpath -buildvcs=false \
      -ldflags "-s -w -buildid= -X 'github.com/gotenberg/gotenberg/v9/cmd.Version=${VERSION}'" \
      -o /out/gotenberg cmd/gotenberg/main.go \
 && cd /out && tar xzf /lok.tgz lok \
 && cd / && grep " lok_${LOK_VERSION#v}_linux_${TARGETARCH}.tar.gz\$" lok.sha | sed 's|  .*|  /lok.tgz|' | sha256sum -c - \
 && cp -r /src/build/chromium-hyphen-data /src/build/chromium-policies /src/build/fonts.conf /out/

FROM debian:13-slim@sha256:8aa5a7bf5a1955bddbe7d74fcdd0b91ab30e74362a8b73af672b0481b35b44a0
# tini reaps the processes Chromium and LibreOffice leave behind. curl stays because the
# Kept so container health checks can call `curl /health` via /bin/sh.
# Fonts: metric-compatible Carlito and Caladea plus Liberation for Office documents, DejaVu as the
# fallback, Noto Color Emoji for e-mail. No CJK and no other Noto scripts (Swedish and English).
# LibreOffice comes from trixie-backports because lok is built against its LibreOfficeKit.
# libexttextcat-data is held on trixie: -t trixie-backports would pick the newer data package, but
# libreoffice-core still needs trixie's libexttextcat-2.0-0, which requires the data of its own version.
RUN --mount=type=cache,target=/var/cache/apt,sharing=locked \
    --mount=type=cache,target=/var/lib/apt,sharing=locked \
    rm -f /etc/apt/apt.conf.d/docker-clean \
 && printf 'Types: deb\nURIs: http://deb.debian.org/debian\nSuites: trixie-backports\nComponents: main\nSigned-By: /usr/share/keyrings/debian-archive-keyring.pgp\n' \
      > /etc/apt/sources.list.d/backports.sources \
 && apt-get update -qq \
 && apt-get upgrade -yqq \
 && DEBIAN_FRONTEND=noninteractive apt-get install -y -qq --no-install-recommends \
      ca-certificates tini curl chromium \
      fonts-crosextra-carlito fonts-crosextra-caladea fonts-liberation fonts-dejavu-core fonts-noto-color-emoji \
 && DEBIAN_FRONTEND=noninteractive apt-get install -y -qq --no-install-recommends -t trixie-backports \
      libreoffice-writer libreoffice-calc libreoffice-impress libexttextcat-data/trixie \
 && groupadd --gid 1001 gotenberg \
 && useradd --uid 1001 --gid gotenberg --groups root --home-dir /home/gotenberg --no-create-home --shell /usr/sbin/nologin gotenberg \
 && install -d -o 1001 -g 0 -m 775 /home/gotenberg \
# Prune what neither Chromium nor LibreOffice reads headless: docs, locales, Mesa's LLVM software
# rasterizer (Chromium brings SwiftShader and runs with the GPU off), LibreOffice's gallery,
# templates and wizards, and Chromium's UI translations other than English and Swedish.
 && rm -rf /usr/share/doc /usr/share/man /usr/share/info /usr/share/lintian /usr/share/locale \
      /usr/lib/*-linux-gnu/libLLVM* /usr/lib/*-linux-gnu/libgallium* /usr/lib/*-linux-gnu/libz3* \
      /usr/lib/*-linux-gnu/dri /usr/lib/libreoffice/share/gallery /usr/lib/libreoffice/share/template \
      /usr/lib/libreoffice/share/wizards /usr/lib/libreoffice/CREDITS.fodt \
      /usr/share/libreoffice/share/config/images_colibre_dark*.zip /usr/share/icons /usr/lib/chromium/libVkLayer_* \
 && find /usr/lib/*-linux-gnu/gconv -name '*.so' ! -name 'ISO8859-1.so' ! -name 'ISO8859-15.so' \
      ! -name 'UTF-16.so' ! -name 'UTF-32.so' ! -name 'UNICODE.so' ! -name 'CP1252.so' ! -name 'UCS-*' -delete \
 && find /usr/lib/chromium/locales -name '*.pak' ! -name en-US.pak ! -name sv.pak -delete \
 && find / -xdev -type f -perm /6000 -exec chmod a-s {} + \
 && rm -f /usr/bin/apt /usr/bin/apt-get /usr/bin/apt-cache /usr/bin/apt-config /usr/bin/apt-key /usr/bin/apt-mark

COPY --from=go /out/gotenberg /out/lok /usr/bin/
COPY --from=go --chown=1001:0 /out/chromium-hyphen-data /opt/gotenberg/chromium-hyphen-data
COPY --from=go /out/chromium-policies /etc/chromium/policies/managed
COPY --from=go /out/fonts.conf /etc/fonts/conf.d/100-gotenberg.conf

ENV LANG=C.UTF-8 LC_ALL=C.UTF-8 TZ=UTC \
    CHROMIUM_BIN_PATH=/usr/bin/chromium CHROMIUM_HYPHEN_DATA_DIR_PATH=/opt/gotenberg/chromium-hyphen-data \
    LIBREOFFICE_BIN_PATH=/usr/lib/libreoffice/program/soffice.bin LOK_BIN_PATH=/usr/bin/lok \
    GOTENBERG_VERSIONS_DIR_PATH=/opt/gotenberg/versions \
    OTEL_TRACES_EXPORTER=none OTEL_METRICS_EXPORTER=none OTEL_LOGS_EXPORTER=none
# Versions are written at build time so the process need not spawn the binaries to report them.
RUN mkdir -p "$GOTENBERG_VERSIONS_DIR_PATH" \
 && for b in chromium:"$CHROMIUM_BIN_PATH" libreoffice-api:"$LIBREOFFICE_BIN_PATH" lok:"$LOK_BIN_PATH"; do \
      "${b#*:}" --version 2> /dev/null | head -n1 | tr -d '\r\n' > "$GOTENBERG_VERSIONS_DIR_PATH/${b%%:*}" || :; \
    done

USER 1001:1001
WORKDIR /home/gotenberg
EXPOSE 3000
ENTRYPOINT ["/usr/bin/tini", "--"]
CMD ["gotenberg"]
