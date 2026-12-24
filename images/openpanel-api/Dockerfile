# syntax=docker/dockerfile:1
# OpenPanel v3 api and worker (one image, ROLE=api|worker|all as upstream), on Bun from TypeScript
# source as upstream runs it, built from the tagged AGPL source (upstream's v3 images are
# supporters-only).
#   bun run src/main.ts   (cwd /app/apps/api)   the default; ROLE=worker for the queue consumers
#   bun /app/migrate.ts                          one-shot migrations, not run at boot
#   bun /app/start.ts                            migrations first when MIGRATE_ON_START=true, then the server
# The entrypoint is env-exec (secrets from /run/secrets/app.env). Set AUTOMATIC_MIGRATIONS=false once
# the migrations have run. Health: GET /healthcheck (api),
# GET /healthz/ready (worker), checked from outside. Prisma's engine is the glibc library build, so
# no Alpine; the final stage is distroless with no shell, curl or package manager.
# Stages are not --platform=$BUILDPLATFORM: Prisma's engine and the native addons are generated for
# the platform they are built on.
ARG BUN=oven/bun:1.4.5-slim@sha256:b780593f3e10918cbdaec3d5a08d52224b9198069a65eb47812085c2ec007643
ARG BUN_DISTROLESS=oven/bun:1.4.5-distroless@sha256:3a210956422ad81cf7532e1fc1f2eb9275d6ef4c2337a9d25d530f798e80726a
ARG BASE=gcr.io/distroless/cc-debian13@sha256:d3060f1f46d2e4b2e11b5dfc1244df4402ec9f3e3cc2ecca5eae6bd1ee76890a
# renovate: datasource=npm depName=prisma
ARG PRISMA_VERSION=6.14.0
ARG VERSION

FROM ghcr.io/ecleangg/env-exec:1.0.0-r3@sha256:d9e5432afb0f214b08a59950c8d60c16de60fb787bf5a6e1f4ab8d4341e165b5 AS env-exec

FROM scratch AS src
ARG VERSION
ADD https://github.com/Openpanel-dev/openpanel.git#v${VERSION} /

# ---- build: workspace install with dev dependencies, then the codegen the source needs
# (the Prisma client, the geo and datacenter-ASN data), then a production-only install ----
FROM ${BUN} AS build
WORKDIR /app
ENV DATABASE_URL=postgresql://x@localhost/x DATABASE_URL_DIRECT=postgresql://x@localhost/x
COPY --from=src /package.json /bun.lock /bunfig.toml ./
COPY --from=src /patches patches/
COPY --from=src /apps apps/
COPY --from=src /packages packages/
COPY --from=src /tooling tooling/
# Overrides for the fixed releases of what upstream's lockfile pins vulnerable (Trivy HIGH/CRITICAL);
# merged into the root package.json, so the lockfile re-resolves. Drop each once upstream's lock does.
COPY overrides.json /tmp/overrides.json
RUN bun -e 'const f="package.json",p=await Bun.file(f).json();Object.assign(p.overrides,await Bun.file("/tmp/overrides.json").json());await Bun.write(f,JSON.stringify(p,null,2))'
RUN --mount=type=cache,target=/root/.bun/install/cache \
    bun install --linker=isolated && bun run codegen
# domutils 4.1.0 (overrides.json) no longer re-exports domhandler's node tests, which cheerio-select and css-select
# call ("adapter.isTag is not a function" without them): add them back. Its file ends without a newline.
# Production closure of the api only, inheriting the generated sources. Then cut what a running
# server never reads: sourcemaps, typings, markdown, tests, the musl native variants, mock fixtures,
# and what the api's closure pulls in without loading (Next.js, its SWC, esbuild, TypeScript, vite and
# vitest with rollup and tinypool, h3 2 beta, the Prisma CLI, the other databases' Prisma wasm). The engine gets a fixed name for the env below.
RUN --mount=type=cache,target=/root/.bun/install/cache \
    find . -maxdepth 4 -type d -name node_modules -prune -exec rm -rf {} + \
 && bun install --production --frozen-lockfile --linker=isolated --filter '@openpanel/api' \
 && find node_modules/.bun -maxdepth 1 -name '*musl*' -prune -exec rm -rf {} + \
 && find node_modules packages -type f \( -name '*.map' -o -name '*.d.ts' -o -name '*.d.mts' -o -name '*.d.cts' -o -name '*.md' -o -name '*.test.ts' \) -delete \
 && rm -rf apps/api/scripts apps/api/e2e \
 && for f in node_modules/.bun/domutils@4.*/node_modules/domutils/dist/index.js; do \
      { cat "$f" && printf '\nexport { hasChildren, isCDATA, isComment, isDocument, isTag, isText } from "domhandler";\n'; } > "$f.new" \
      && mv "$f.new" "$f" || exit 1; \
    done \
 && cd node_modules/.bun && rm -rf next@* @next+* playwright-core@* esbuild@* @esbuild+* lightningcss* typescript@* prettier@* prisma@* vite@* vitest@* @vitest+* rollup@* tinypool@* h3@2* @vue+server-renderer@* \
 && find @prisma+client* -type f \( -name '*.cockroachdb.*' -o -name '*.mysql.*' -o -name '*.sqlite.*' -o -name '*.sqlserver.*' \) -delete \
 && cd ../../packages/db/src/generated/prisma && mv libquery_engine-*.so.node libquery_engine.so.node \
# the ClickHouse code migration writes its SQL dump next to itself (writeSqlDump): only that dir is writable
 && chown 65532:65532 ../../code-migrations

# ---- the Prisma CLI with its schema engine, for the one-shot migration only (effect and deepmerge-ts
# overridden: @prisma/config pins vulnerable ones) ----
FROM ${BUN} AS prisma-cli
ARG PRISMA_VERSION
WORKDIR /opt/prisma
RUN --mount=type=cache,target=/root/.bun/install/cache \
    echo '{"name":"prisma-cli","private":true,"overrides":{"effect":"^3.22.1","deepmerge-ts":"8.0.0"}}' > package.json && bun add --exact "prisma@${PRISMA_VERSION}" \
 && find node_modules -name '*.map' -delete \
 && cd node_modules/@prisma/engines && rm libquery_engine* && mv schema-engine-* schema-engine \
 && cd ../../prisma/build && rm query_engine_bg.* query_compiler_bg.*

FROM ${BUN_DISTROLESS} AS bun

FROM ${BASE}
COPY --from=bun /usr/local/bin/bun /usr/local/bin/bun
COPY --from=build /app/node_modules /app/node_modules
COPY --from=build /app/apps/api /app/apps/api
COPY --from=build /app/packages /app/packages
COPY --from=build /app/tooling/typescript /app/tooling/typescript
COPY --from=prisma-cli /opt/prisma /opt/prisma
COPY --from=env-exec /env-exec /env-exec
COPY migrate.ts start.ts /app/
WORKDIR /app/apps/api
# Prisma finds its engines by running openssl/ldconfig, which distroless does not have: name them.
ENV NODE_ENV=production HOME=/tmp \
    PRISMA_QUERY_ENGINE_LIBRARY=/app/packages/db/src/generated/prisma/libquery_engine.so.node \
    PRISMA_SCHEMA_ENGINE_BINARY=/opt/prisma/node_modules/@prisma/engines/schema-engine
EXPOSE 3000
USER 65532:65532
ENTRYPOINT ["/env-exec", "/usr/local/bin/bun"]
CMD ["run", "src/main.ts"]
