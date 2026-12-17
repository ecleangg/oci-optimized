# syntax=docker/dockerfile:1
# ci-runner-manager: our own source (src/), one static Go binary on scratch, uid 65532. vet and the tests (a fake
# Proxmox API on loopback, a fake GitHub behind an interface) run in the build, as env-exec's do. Configuration and
# secrets are files, so no env-exec shim.
FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine3.25@sha256:373193bcdbf03ded14f4fce730caddd5fd877bebf719d7829c50a75589e45c8d AS build
ARG TARGETARCH
ENV CGO_ENABLED=0 GOFLAGS="-trimpath -buildvcs=false"
WORKDIR /src
COPY src/go.mod src/go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY src/ ./
# Symbol table kept (-w only) for the eBPF profiler; Go keeps frame pointers by default.
RUN --mount=type=cache,target=/root/.cache/go-build --mount=type=cache,target=/go/pkg/mod \
    go vet ./... && go test ./... \
 && GOARCH=$TARGETARCH go build -ldflags "-w -buildid=" -o /out/ci-runner-manager .

FROM scratch
# GitHub's service is HTTPS.
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /out/ci-runner-manager /ci-runner-manager
USER 65532:65532
EXPOSE 8080 9190
ENTRYPOINT ["/ci-runner-manager"]
