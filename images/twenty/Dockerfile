# syntax=docker/dockerfile:1
# Twenty CRM, server and worker in one image (the command picks the role, as upstream):
#   node dist/main                       server, serves the frontend
#   node dist/queue-worker/queue-worker  worker
#   node /app/migrate.mjs                one-shot migrations (not run at boot)
# Run migrate.mjs once per release, with the same PG_DATABASE_URL and REDIS_URL, before starting
# the server and worker. No heap flag is baked in: set NODE_OPTIONS=--max-old-space-size=<MiB>
# under the container limit (about 1280 for the server, 512 for the worker).
# Node, not Bun: the compiled server requires ESM-only packages (file-type) from CommonJS, which
# Bun 1.4.5 cannot resolve ("Cannot find package 'file-type'"), so there is no Bun target.
ARG NODE=node:26.15.0-alpine3.25@sha256:86e5f875d14818ce8131f24a3e8936c20694140045b8f03b645e60534852424e
ARG VERSION

# The tagged upstream source; nothing else comes from outside.
FROM scratch AS src
ARG VERSION
ADD https://github.com/twentyhq/twenty.git#twenty/v${VERSION} /

# ---- build: the compiled server and the frontend, on the builder's own platform ----
FROM --platform=$BUILDPLATFORM ${NODE} AS build-base
WORKDIR /app
ENV YARN_ENABLE_TELEMETRY=0 NX_DAEMON=false CI=1
COPY --from=src /package.json /yarn.lock /.yarnrc.yml /tsconfig.base.json /nx.json ./
COPY --from=src /.yarn .yarn
# Node 26 images carry no yarn; nx calls `yarn`, so run the release pinned in .yarnrc.yml.
RUN printf '#!/bin/sh\nexec node /app/.yarn/releases/yarn-*.cjs "$@"\n' > /usr/local/bin/yarn \
 && chmod +x /usr/local/bin/yarn

FROM build-base AS server-build
COPY --from=src /packages/twenty-emails/package.json packages/twenty-emails/
COPY --from=src /packages/twenty-server/package.json packages/twenty-server/
COPY --from=src /packages/twenty-server/patches packages/twenty-server/patches
COPY --from=src /packages/twenty-shared/package.json packages/twenty-shared/
COPY --from=src /packages/twenty-client-sdk/package.json packages/twenty-client-sdk/
COPY --from=src /packages/twenty-oxlint-rules/package.json packages/twenty-oxlint-rules/
RUN --mount=type=cache,target=/root/.yarn/berry/cache \
    node .yarn/releases/yarn-*.cjs workspaces focus twenty-monorepo twenty-server twenty-emails twenty-shared twenty-client-sdk
COPY --from=src /packages/twenty-emails packages/twenty-emails
COPY --from=src /packages/twenty-shared packages/twenty-shared
COPY --from=src /packages/twenty-client-sdk packages/twenty-client-sdk
COPY --from=src /packages/twenty-server packages/twenty-server
RUN npx nx run twenty-server:lingui:extract && npx nx run twenty-server:lingui:compile \
 && npx nx run twenty-emails:lingui:extract && npx nx run twenty-emails:lingui:compile \
 && npx nx run twenty-server:build \
 && find packages/*/dist \( -name '*.map' -o -name '*.d.ts' \) -delete \
 && rm -rf packages/twenty-server/dist/packages/twenty-server/test

FROM build-base AS front-build
COPY --from=src /packages/twenty-ui/package.json packages/twenty-ui/
COPY --from=src /packages/twenty-shared/package.json packages/twenty-shared/
COPY --from=src /packages/twenty-front/package.json packages/twenty-front/
COPY --from=src /packages/twenty-front-component-renderer/package.json packages/twenty-front-component-renderer/
COPY --from=src /packages/twenty-sdk/package.json packages/twenty-sdk/
COPY --from=src /packages/twenty-client-sdk/package.json packages/twenty-client-sdk/
RUN --mount=type=cache,target=/root/.yarn/berry/cache \
    node .yarn/releases/yarn-*.cjs workspaces focus twenty-monorepo twenty-front twenty-front-component-renderer twenty-ui twenty-shared twenty-sdk twenty-client-sdk
COPY --from=src /packages/twenty-front packages/twenty-front
COPY --from=src /packages/twenty-front-component-renderer packages/twenty-front-component-renderer
COPY --from=src /packages/twenty-ui packages/twenty-ui
COPY --from=src /packages/twenty-shared packages/twenty-shared
COPY --from=src /packages/twenty-sdk packages/twenty-sdk
COPY --from=src /packages/twenty-client-sdk packages/twenty-client-sdk
RUN npx nx run twenty-front:lingui:extract && npx nx run twenty-front:lingui:compile \
 && NODE_OPTIONS=--max-old-space-size=8192 npx nx build twenty-front \
 && find packages/twenty-front/build -name '*.map' -delete

# ---- runtime dependencies, installed on the target platform (native addons: sharp, bcrypt) ----
# Production deps only, no install scripts (enableScripts: false upstream), pruned of everything
# a running server never reads: sourcemaps, typings, markdown, and top-level test/docs/example
# folders of each package (nested ones can be code, e.g. googleapis/apis/docs).
FROM ${NODE} AS deps
WORKDIR /app
ENV YARN_ENABLE_TELEMETRY=0
COPY --from=src /package.json /yarn.lock /.yarnrc.yml ./
COPY --from=src /.yarn .yarn
COPY --from=src /packages/twenty-emails/package.json packages/twenty-emails/
COPY --from=src /packages/twenty-server/package.json packages/twenty-server/
COPY --from=src /packages/twenty-server/patches packages/twenty-server/patches
COPY --from=src /packages/twenty-shared/package.json packages/twenty-shared/
COPY --from=src /packages/twenty-client-sdk/package.json packages/twenty-client-sdk/
COPY --from=src /packages/twenty-oxlint-rules/package.json packages/twenty-oxlint-rules/
# tar 7.x (e2b, via the lockfile's ^7 ranges) carries 40+ HIGH advisories fixed in 8.0.2+, and
# unzipper 0.12.3 a zip-slip fixed in 0.12.5; force the fixed releases (tar 8.0.5 is the one the
# server already locks; newer 8.1.x is inside the 3-day npm age gate). Drop once upstream's lock does.
RUN node -e 'const f="package.json",p=JSON.parse(require("fs").readFileSync(f));Object.assign(p.resolutions,{tar:"8.0.5",unzipper:"0.12.5"});require("fs").writeFileSync(f,JSON.stringify(p))'
RUN --mount=type=cache,target=/root/.yarn/berry/cache \
    node .yarn/releases/yarn-*.cjs workspaces focus --production twenty-emails twenty-shared twenty-client-sdk twenty-server \
 && find node_modules -type f \( -name '*.map' -o -name '*.d.ts' -o -name '*.d.mts' -o -name '*.d.cts' -o -name '*.md' -o -name '*.markdown' \) -delete \
 && for d in test tests __tests__ docs example examples .github; do rm -rf node_modules/*/$d node_modules/@*/*/$d; done \
 && rm -rf node_modules/.cache node_modules/.yarn-state.yml \
    node_modules/sentry node_modules/@lingui/format-po node_modules/@lingui/conf node_modules/cloudflare/src
# googleapis ships ~340 generated API clients; the server uses gmail, calendar and people (plus
# oauth2): drop the rest, their lines in the registry, and the package's re-export of all of them.
RUN cd node_modules/googleapis/build/src/apis \
 && for d in *; do case $d in gmail|calendar|people|oauth2|index.js) ;; *) rm -rf "$d" ;; esac; done \
 && awk '!/_1/ || /(^|[^a-zA-Z0-9])(gmail|calendar|people|oauth2)_1/' index.js > i && mv i index.js
COPY googleapis-index.js node_modules/googleapis/build/src/index.js

# ---- the app tree: code and modules, read-only to the runtime user ----
FROM scratch AS app
COPY --from=deps /app/node_modules /app/node_modules
COPY --from=server-build /app/packages/twenty-server/package.json /app/packages/twenty-server/
COPY --from=server-build /app/packages/twenty-server/dist /app/packages/twenty-server/dist
COPY --from=server-build /app/packages/twenty-shared/package.json /app/packages/twenty-shared/
COPY --from=server-build /app/packages/twenty-shared/dist /app/packages/twenty-shared/dist
COPY --from=server-build /app/packages/twenty-emails/package.json /app/packages/twenty-emails/
COPY --from=server-build /app/packages/twenty-emails/dist /app/packages/twenty-emails/dist
COPY --from=server-build /app/packages/twenty-client-sdk/package.json /app/packages/twenty-client-sdk/
COPY --from=server-build /app/packages/twenty-client-sdk/dist /app/packages/twenty-client-sdk/dist
COPY --from=front-build /app/packages/twenty-front/build /app/packages/twenty-server/dist/front
COPY migrate.mjs /app/migrate.mjs

# ---- node: scratch plus the node binary and the libraries it links ----
# No shell, npm, yarn or psql: migrations run through migrate.mjs. (Python is only for the optional
# local code interpreter, which this deployment does not use.)
FROM ${NODE} AS node-rt
RUN mkdir -p /out/usr/local/bin /out/lib /out/usr/lib /out/tmp /out/state \
 && chmod 1777 /out/tmp && chown 1000:1000 /out/state \
 && cp /usr/local/bin/node /out/usr/local/bin/ \
 && cp -a /lib/ld-musl-* /out/lib/ \
 && cp -a /usr/lib/libstdc++.so.6* /usr/lib/libgcc_s.so.1 /usr/lib/libatomic.so.1* /out/usr/lib/

FROM scratch AS node
ARG VERSION
COPY --from=node-rt /out/ /
COPY --from=app /app /app
# Local file storage; only used with STORAGE_TYPE=local.
COPY --from=node-rt --chown=1000:1000 /out/state /app/packages/twenty-server/.local-storage
WORKDIR /app/packages/twenty-server
ENV PATH=/usr/local/bin NODE_ENV=production APP_VERSION=${VERSION}
EXPOSE 3000
USER 1000:1000
ENTRYPOINT ["node"]
CMD ["dist/main"]
