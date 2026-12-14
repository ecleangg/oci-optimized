# syntax=docker/dockerfile:1
# Postiz frontend (Next.js, standalone output). Node (distroless); Bun was measured
# and used more idle memory (93 vs 69 MiB) at the same size. linux/amd64 only: the install and
# Next's SWC/sharp natives run on the target platform, so there is no BUILDPLATFORM split for the build stage.
ARG VERSION=2.26.2

# Upstream source at the release tag, with our patches applied (alpine+git only live in this stage).
FROM --platform=$BUILDPLATFORM alpine:3.25@sha256:69447917796609cfd4bc55d0e4989e311549510ca3c5ee4eb768e25dce5f78bc AS src
ARG VERSION
RUN apk add --no-cache git
ADD https://github.com/gitroomhq/postiz-app.git#v${VERSION} /src
COPY patches/ /patches/
RUN cd /src && git apply --whitespace=nowarn /patches/*.patch

FROM node:22-trixie-slim@sha256:8aab0e10f343ab58893adc2250a47ec2bd1d3bf0d255e2d971a3045abbaea4e1 AS build
ENV CI=1 PNPM_HOME=/pnpm NEXT_TELEMETRY_DISABLED=1 PATH=/tools/node_modules/.bin:$PATH
WORKDIR /src
# Build tools (pnpm, and @vercel/nft for the tracer) from tools/package-lock.json: every package pinned by its
# integrity hash (Scorecard Pinned-Dependencies); Renovate bumps them through the lockfile.
COPY tools/package.json tools/package-lock.json /tools/
RUN --mount=type=cache,target=/root/.npm npm ci --prefix /tools --ignore-scripts --no-audit --no-fund
COPY --from=src /src/ ./
RUN --mount=type=cache,id=pnpm-store,target=/pnpm/store \
    pnpm install --frozen-lockfile --config.node-linker=hoisted --config.store-dir=/pnpm/store
RUN --mount=type=cache,target=/src/apps/frontend/.next/cache \
    cd apps/frontend && NODE_OPTIONS=--max-old-space-size=6144 pnpm run build
# Standalone server, then the static files and public/ next to it (Next does not copy them). The trace
# pulls in Prisma (the page code imports the client but never opens a database: no Rust query engine, no wasm)
# and sharp's musl libvips, which a glibc image never loads.
RUN mkdir /out && cd apps/frontend/.next \
    && cp -a standalone/. /out/ && mkdir -p /out/apps/frontend/.next \
    && cp -a static /out/apps/frontend/.next/static && cp -a ../public /out/apps/frontend/public \
    && find /out -type f \( -name '*.map' -o -name '*.md' -o -name '*.d.ts' -o -name '*.nft.json' \) -delete \
    && rm -f /out/node_modules/.prisma/client/libquery_engine* /out/node_modules/@prisma/client/runtime/*.wasm* \
    && rm -rf /out/node_modules/@img/*musl*

# Node, distroless, no shell.
FROM gcr.io/distroless/nodejs22-debian13@sha256:18cfb30cddc42315df630272b093422e18cc692168fc5c0d46b201a1735c250b
WORKDIR /app/apps/frontend
COPY --from=build /out/ /app/
ENV NODE_ENV=production NO_COLOR=1 PORT=4200 HOSTNAME=0.0.0.0
EXPOSE 4200
USER 65532:65532
CMD ["server.js"]
