# syntax=docker/dockerfile:1
# env-exec: static secrets-file loader, copied into other images with
#   COPY --from=ghcr.io/ecleangg/env-exec:<tag>@<digest> /env-exec /env-exec
# It execs the app at once, so it carries no symbols and no frame-pointer concerns.
FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine3.25@sha256:373193bcdbf03ded14f4fce730caddd5fd877bebf719d7829c50a75589e45c8d AS build
ARG VERSION TARGETARCH
ENV CGO_ENABLED=0 GOFLAGS="-trimpath -buildvcs=false"
WORKDIR /src
COPY src/ ./
RUN --mount=type=cache,target=/root/.cache/go-build \
    go vet ./... && go test ./... \
 && GOARCH=$TARGETARCH go build -ldflags "-s -w -buildid= -X main.version=${VERSION}" -o /env-exec .

FROM scratch
COPY --from=build /env-exec /env-exec
USER 65532:65532
ENTRYPOINT ["/env-exec"]
