# openpanel-dashboard

[OpenPanel](https://github.com/Openpanel-dev/openpanel) v3.40.5 dashboard (TanStack Start on Nitro `node-server`), built from tag `v3.40.5` (AGPL-3.0-only). Upstream image: `lindesvard/openpanel-dashboard`.

## Differences from upstream

- **Built from public source.** Upstream v3 images are supporters-only; this image builds directly from the public AGPL source, with one small patch (below).
- **No request options in SSR error logs.** `patches/0001` drops them from `[tRPC SSR Error]`: they hold the visitor's cookies.
- **Node on `scratch`.** Contains only the Node 26 binary, its musl shared libraries, and the Nitro `.output` directory. Runs as UID/GID `1000` with no shell, `curl`, or package manager.
- **Security overrides.** `overrides.json` pins patched versions for vulnerable transitive dependencies (`seroval`, `seroval-plugins`, `@trpc/server`) until upstream updates its lockfile.
- **`esm-env` compatibility.** Copies `esm-env-runtime` to `esm-env` inside Nitro's output so `@number-flow/react` resolves during SSR, matching upstream.
- **Self-hosted build.** Built with `SELF_HOSTED=1`, bundling the `op1.js` and `op1-replay.js` tracking scripts.
- **Secrets via `env-exec`.** The entrypoint is `/env-exec node`: it loads `KEY=VALUE` lines from `/run/secrets/app.env` (or `ENV_EXEC_FILE`) into the environment, then replaces itself with Node. A missing file is ignored.
- **No baked-in heap limit.** Configure Node memory limits at runtime.

## Usage

- Exposes port `3000` (`PORT=3000`); default command is `/env-exec node .output/server/index.mjs`.
- Required runtime environment variables include `SELF_HOSTED=true`, `API_URL`, `DASHBOARD_URL`, and `COOKIE_SECRET`.
- Set `NODE_OPTIONS=--max-old-space-size=<MiB>` below your container memory limit.
- **Health check:** Probe `GET /api/healthcheck` externally; `curl` is not installed.

## Security exceptions

`.trivyignore` suppresses `gcp-service-account`, which false-positives on placeholder GCS storage form help text (`{"type": "service_account", ...}`) in the bundled JS. Verified in the built image: no key material is present.
