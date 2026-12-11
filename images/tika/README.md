# tika

[Apache Tika](https://github.com/apache/tika) server 4.3.0 (standard flavor, without Tesseract or GDAL) on a trimmed Temurin 25 JRE. Compared against `apache/tika:4.3.0`.

## Differences from upstream

- **Verified binary, no OCR.** Built from the official Apache `tika-server-standard` archive verified against Apache GPG keys. Omits OCR (handle OCR externally if needed); the build verifies `.docx` and `.pdf` text extraction.
- **Custom `jlink` JRE on distroless.** Bundles only the JVM modules required by Tika (plus `charsets`, `crypto.ec`, `unsupported`, and `management`) onto `gcr.io/distroless/cc-debian13`. No JDK, shell, package manager, `curl`, or setuid files.
- **Non-root and read-only friendly.** Runs as UID/GID `65532` and writes only to `/tmp`, supporting a read-only root filesystem and `--cap-drop ALL`.
- **Startup and memory tuning.** Generates AppCDS archives at build time for both the server and forked parser JVM, and configures `SerialGC`, `-Xss512k`, `-Xms16m`, C1-only tiered compilation, and tight heap free ratios.
- **Single parser JVM.** Sets `pipes.numClients: 1` in `/opt/tika/tika-config.json` instead of pre-starting four parser JVMs.
- **No baked-in XML entity limits.** Does not carry over upstream's `JAVA_TOOL_OPTIONS` XML entity limits; pass them via `JAVA_TOOL_OPTIONS` if required.
- **Listening address.** Listens on `0.0.0.0:9998` with `-c /opt/tika/tika-config.json`.

## Usage

- Exposes port `9998`; readiness endpoint is `GET /tika`.
- **Health check:** Probe `GET /tika` externally; no `HEALTHCHECK` or `curl` is included.
- Customize JVM flags via `JAVA_TOOL_OPTIONS` (for example, `-XX:MaxRAMPercentage=40`).

## Security exceptions

None (no `.trivyignore`).
