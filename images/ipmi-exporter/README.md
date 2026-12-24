# ipmi-exporter

[ipmi_exporter](https://github.com/prometheus-community/ipmi_exporter) v1.11.1 (Apache-2.0), built from the release source and published as `ghcr.io/ecleangg/ipmi-exporter`. It reads a BMC's temperature, fan and voltage sensors over IPMI 2.0 (UDP 623) with FreeIPMI.

- **Distroless, no shell.** Runs on `gcr.io/distroless/base-debian13:nonroot` (UID/GID `65532`) with FreeIPMI's `ipmi-sensors` and the libraries it loads from Debian 13. FreeIPMI's `ipmimonitoring` is a shell script that only calls `ipmi-sensors`, so the module file calls `ipmi-sensors` directly (`collector_cmd`).
- **Password from a file.** ipmi_exporter takes the BMC password only inline in its config. `ipmi-start` (`src/`) copies `/etc/ipmi_exporter/ipmi.yml.tmpl` to `/tmp/ipmi.yml` (mode 0600) with the password from `IPMI_PASSWORD_FILE` (default `/run/secrets/ipmi-password`) put in as a quoted string, then execs the exporter. `IPMI_PASSWORD_REQUIRED=1` fails the start without it. The image needs a writable `/tmp` (also FreeIPMI's sensor cache, `HOME=/tmp`).
- **One module, `sensors`.** User `otel` (read-only), LAN 2.0, only the `ipmi` collector, sensors of type Temperature, Fan and Voltage, those reading N/A left out. Scrape `/ipmi?target=<bmc>&module=sensors`. The exporter's `/metrics` runs the in-band collectors, which need `/dev/ipmi0` and fail here.
- **Capabilities.** None: IPMI over LAN is plain UDP.
