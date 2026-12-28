# syntax=docker/dockerfile:1
# OpenPanel v3 dashboard (TanStack Start on Nitro node-server): the standalone `.output` on Node.
#   /env-exec node .output/server/index.mjs   (env-exec loads secrets from /run/secrets/app.env)
# Built from the tagged AGPL source; upstream's v3 images are supporters-only.
# Node, not Bun: Nitro's `node-server` preset is what upstream builds and tests, and its bundled SSR
# server needs a patch for the `bun` preset. The runtime is Node on scratch, so no shell or curl;
# health is checked from outside (GET /api/healthcheck). Set NODE_OPTIONS=--max-old-space-size=<MiB>
# under the container limit.
ARG BUN=oven/bun:1.5.0-alpine@sha256:7e147893b5d516a55e86dddb9e2613c9ff255533f43d88ae870f5fc86e897645
ARG NODE=node:26.15.1-alpine3.25@sha256:5f34ae846dc28d3666d2929d94301a3cf79ca946c36f467525ee869dfb171e33
ARG VERSION

FROM ghcr.io/ecleangg/env-exec:1.0.0-r3@sha256:d9e5432afb0f214b08a59950c8d60c16de60fb787bf5a6e1f4ab8d4341e165b5 AS env-exec

FROM scratch AS src
ARG VERSION
ADD https://github.com/Openpanel-dev/openpanel.git#v${VERSION} /

# ---- build: one workspace install (the build reads sibling packages), then vite build ----
FROM --platform=$BUILDPLATFORM ${BUN} AS build
WORKDIR /app
ENV NITRO=1 SELF_HOSTED=1
COPY --from=src /package.json /bun.lock /bunfig.toml ./
COPY --from=src /patches patches/
COPY --from=src /apps apps/
COPY --from=src /packages packages/
COPY --from=src /tooling tooling/
# Ours (each file says why).
COPY patches /tmp/patches
RUN apk add --no-cache patch \
 && for p in /tmp/patches/*.patch; do patch -p1 --forward --fuzz=0 --no-backup-if-mismatch -i "$p" || exit 1; done
# Overrides for the fixed releases of what upstream's lockfile pins vulnerable (Trivy HIGH/CRITICAL);
# merged into the root package.json, so the lockfile re-resolves. Drop each once upstream's lock does.
COPY overrides.json /tmp/overrides.json
RUN bun -e 'const f="package.json",p=await Bun.file(f).json();Object.assign(p.overrides,await Bun.file("/tmp/overrides.json").json());await Bun.write(f,JSON.stringify(p,null,2))'
RUN --mount=type=cache,target=/root/.bun/install/cache \
    bun install --linker=isolated
# The tracking scripts the self-hosted dashboard serves.
COPY --from=src /apps/public/public/op1.js /apps/public/public/op1-replay.js apps/start/public/
# Nitro's output ships `esm-env-runtime` where @number-flow/react imports `esm-env` (as upstream's
# image does): alias it, as the SSR server resolves it at run time.
RUN cd apps/start && bun run build \
 && find .output -name '*.map' -delete \
 && m=.output/server/node_modules && test -d $m/esm-env-runtime \
 && if [ ! -d $m/esm-env ]; then \
      mkdir $m/esm-env && cp $m/esm-env-runtime/node.js $m/esm-env/index.js \
   && echo '{"name":"esm-env","version":"1.1.4","type":"module","exports":"./index.js"}' > $m/esm-env/package.json; \
    fi

# ---- node: scratch plus the node binary and the libraries it links ----
FROM ${NODE} AS node-rt
RUN mkdir -p /out/usr/local/bin /out/lib /out/usr/lib /out/tmp \
 && chmod 1777 /out/tmp \
 && cp /usr/local/bin/node /out/usr/local/bin/ \
 && cp -a /lib/ld-musl-* /out/lib/ \
 && cp -a /usr/lib/libstdc++.so.6* /usr/lib/libgcc_s.so.1 /usr/lib/libatomic.so.1* /out/usr/lib/

FROM scratch
ARG VERSION
COPY --from=node-rt /out/ /
COPY --from=env-exec /env-exec /env-exec
# Proxmox VE's container setup resolves /etc/passwd in the rootfs and refuses to create one without it.
COPY <<EOF /etc/passwd
node:x:1000:1000:node:/app:/sbin/nologin
EOF
COPY <<EOF /etc/group
node:x:1000:
EOF
COPY --from=build /app/apps/start/.output /app/.output
WORKDIR /app
ENV PATH=/usr/local/bin NODE_ENV=production PORT=3000
EXPOSE 3000
USER 1000:1000
ENTRYPOINT ["/env-exec", "node"]
CMD [".output/server/index.mjs"]
