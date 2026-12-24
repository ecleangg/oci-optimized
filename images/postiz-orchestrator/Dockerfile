# syntax=docker/dockerfile:1
# Postiz orchestrator (Temporal worker + cron). Built from the upstream monorepo tag; runs on Node (distroless).
# Bun is not used: the Temporal worker runs workflows in `vm` contexts and loads a native core-bridge,
# neither of which Bun supports (see image.yml). It runs the same tsc output plus a traced, pruned node_modules.
# linux/amd64 only: the install, Prisma generate and the native addons (bcrypt, canvas, sharp,
# Temporal core-bridge) all run on the target platform, so there is no BUILDPLATFORM split.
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
# hoisted: plain node_modules paths, which the tracer below lists and tar copies as they are.
RUN --mount=type=cache,id=pnpm-store,target=/pnpm/store \
    pnpm install --frozen-lockfile --config.node-linker=hoisted --config.store-dir=/pnpm/store
# domutils 4.1.0 (patches/0004-security-overrides.patch) no longer re-exports domhandler's node tests, which cheerio-select and css-select 5
# call ("adapter.isTag is not a function" without them). Its file ends without a newline.
RUN printf '\nexport { hasChildren, isCDATA, isComment, isDocument, isTag, isText } from "domhandler";\n' \
      >> node_modules/domutils/dist/index.js \
    && node -e "require('cheerio').load('<p>a</p>')('p').text() === 'a' || process.exit(1)"
RUN cd apps/orchestrator && NODE_OPTIONS=--max-old-space-size=4096 pnpm run build
# Workflows are bundled once here (patch 0003) instead of with webpack at every start.
RUN node -e "require('@temporalio/worker').bundleWorkflowCode({workflowsPath: require.resolve('/src/apps/orchestrator/dist/apps/orchestrator/src/workflows')}).then((b) => require('fs').writeFileSync('/src/workflow-bundle.js', b.code))"
COPY trace.mjs /tools/
# The app plus the generated Prisma client's files (its wasm is read by path, which the tracer cannot see).
RUN mkdir /out && cd /src \
    && node /tools/trace.mjs /src apps/orchestrator/dist/apps/orchestrator/src/main.js > /tmp/files \
    && find node_modules/.prisma/client -type f ! -name '*.d.ts' ! -name '*edge*' ! -name 'wasm*' ! -name '*browser*' >> /tmp/files \
    && tar -cf - -T /tmp/files | tar -xf - -C /out \
    && mv /out/apps/orchestrator/dist /out/dist && cp workflow-bundle.js /out/

# Node, distroless, no shell.
FROM gcr.io/distroless/nodejs22-debian13@sha256:18cfb30cddc42315df630272b093422e18cc692168fc5c0d46b201a1735c250b
WORKDIR /app
COPY --from=build /out/ ./
ENV NODE_ENV=production NO_COLOR=1 TEMPORAL_WORKFLOW_BUNDLE=/app/workflow-bundle.js
# Health: GET /health/status (checks Temporal).
EXPOSE 3002
USER 65532:65532
CMD ["--experimental-require-module", "dist/apps/orchestrator/src/main.js"]
