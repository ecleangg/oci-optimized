# syntax=docker/dockerfile:1
# env-exec: static secrets-file loader, copied into other images with
#   COPY --from=ghcr.io/ecleangg/env-exec:<tag>@<digest> /env-exec /env-exec
FROM golang:1.27-alpine@sha256:cf2fc05a29c7c40e7e14c6528ed5ca016d2b82daa1104c8004d9679589c7ed4d AS build
ARG VERSION
WORKDIR /src
COPY src/ ./
RUN CGO_ENABLED=0 go vet ./... && CGO_ENABLED=0 go test ./... \
 && CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /env-exec .

FROM scratch
COPY --from=build /env-exec /env-exec
USER 65532:65532
ENTRYPOINT ["/env-exec"]
