# ci-runner-manager

Our own small Go service (source in `src/`; there is no upstream). It runs the CI's ephemeral runners: it listens to GitHub's runner scale sets (the official `actions/scaleset` client, outbound long-polls only), and for every job assigned to a pool it clones a job container from the golden template through the Proxmox API, hands it a one-job JIT runner config, and destroys it afterwards. It also reaps guests that are stuck or have no owner. Deployed by `ecleangg/infra` (`apps/ci-runner-manager`); the design, the credentials and the operations are in that repository's `docs/runbooks/ci-runner-manager.md`.

## How it runs

- Everything is a file: `/etc/ci-runner-manager/config.json` (pools, labels, caps, sizes, the Proxmox and GitHub settings; unknown keys are an error) and, from `/run/secrets`, the GitHub App's private key and the Proxmox API token. No environment variables, no flags except `-config` and `-check` (validate the config and exit).
- One scale set per pool. A pass runs on every GitHub message and every 30 s: for each pool it makes `min(assigned jobs, pool cap)` minus the runners it has, within the backend's total cap. Jobs above a cap wait.
- Backends: `lxc` (linked clones of the Linux template into a Proxmox pool, vmids from a fixed range, a hard memory cap, no swap) and `windows` (a placeholder until the Windows template exists). Both implement `Create(jit, size) -> id`, `Reap(id)`, `List()`.
- The Linux template is found by tag, not by id: exactly one template of the job pool tagged `ci-current` (the template build alternates two slots and moves the tag); none or several is an error and no clone is made. The toolcache mount is the template's own `lxc.mount.entry`, copied by the clone: the manager sets no mount, feature or raw key.
- The JIT config reaches a container through the manager's mailbox (`GET :8080/jit`): released once, only to the source address the manager assigned, for a few minutes. Nothing is logged that contains it.
- Reaping: a runner that took no job in 10 minutes, a guest older than 6 hours, a guest nobody owns, a finished job's guest. A restart adopts the guests it finds; shutdown destroys none.
- The `deploy` label is refused at config load: it belongs to the deploy runner, never to CI.
- `:9190` serves `/healthz` and `/metrics` with five series, each read by an alert: `ci_runner_manager_runners`, `_assigned_jobs`, `_reaped_total`, `_create_failures_total`, `_listener_failures_total`.
- Logs are JSON on stdout (`info`). Static binary on `scratch`, uid 65532, symbol table kept for the eBPF profiler.

## Tests

`go test ./...` in `src/` (the Dockerfile runs it): a fake Proxmox API over HTTP (clone, config, start, stop, destroy, tasks), a fake GitHub behind the `GitHub` interface, and a fake backend for the manager's caps, reaping and adoption. `test/smoke.sh` runs the built image's `-check` on the sample config and on one with the `deploy` label, which it must refuse.
