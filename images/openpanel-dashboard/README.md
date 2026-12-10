# openpanel-dashboard

[OpenPanel](https://github.com/Openpanel-dev/openpanel) v3.33.0 dashboard (TanStack Start on Nitro `node-server`), built from the `v3.33.0` tag. Upstream image: `lindesvard/openpanel-dashboard`. Licence AGPL-3.0-only.

## Differences from upstream

- **Built from source.** Upstream's v3 images are supporters-only; this one is built from the public AGPL source. Application code is unpatched.
- **Node on `scratch`.** Just the Node 26 binary, its musl libraries and the Nitro `.output`. No shell, curl or package manager. Runs as uid/gid 1000.
- **Dependency overrides** (`seroval`, `seroval-plugins`, `@trpc/server`) force fixed releases the upstream lockfile pins vulnerable. Dropped once upstream's lock does.
- **`esm-env` alias.** Nitro's output ships `esm-env-runtime` where `@number-flow/react` imports `esm-env`; the build adds an `esm-env` copy so the SSR server resolves it, as upstream's image does.
- Built with `SELF_HOSTED=1`; the tracking scripts `op1.js` and `op1-replay.js` are included.
- No heap flag baked in.

## Using it

- Port 3000 (`PORT=3000`), command `node .output/server/index.mjs`.
- Health: `GET /api/healthcheck`, checked from outside. Curl-based healthchecks cannot run in this image.
- The smoke test runs it with `SELF_HOSTED=true`, `API_URL`, `DASHBOARD_URL` and `COOKIE_SECRET`.
- Set `NODE_OPTIONS=--max-old-space-size=<MiB>` below the container limit.

## Security exceptions

`.trivyignore` ignores the Trivy rule `gcp-service-account`. It matches placeholder help text of the GCS storage form (`{"type": "service_account", ...}`) in the bundled JS; the notes say no key material is present, checked in the built image. The repo-root `.trivyignore` carries the same rule because the shared build workflow reads only that file.
