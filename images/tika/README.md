# tika

Apache Tika server 4.3.0, standard flavour (no tesseract or gdal), on a trimmed JRE (https://github.com/apache/tika). Compared with `apache/tika:4.3.0`.

## Differences from upstream

- Built from the Apache `tika-server-standard` zip, checked against the project's GPG signing keys. OCR is not included; run it elsewhere (for example in paperless). Text extraction from docx and pdf is checked in the build.
- Runtime is a jlink'd Temurin 25 JRE with only the modules the jars need (plus charsets, crypto.ec, unsupported, management), on `distroless/cc-debian13`. No JDK, shell, package manager or curl, no setuid files.
- Runs as uid/gid 65532. It writes only to `/tmp`, so a read-only root filesystem and `--cap-drop ALL` work.
- Faster start and lower memory: AppCDS archives for the server and the forked parser JVM, made at build time; SerialGC, `-Xss512k`, `-Xms16m`, tiered compilation stopped at C1, small heap free ratios.
- One parser JVM (`pipes.numClients: 1` in `/opt/tika/tika-config.json`), not four pre-started ones.
- Not kept from upstream: the XML entity limits in its `JAVA_TOOL_OPTIONS`. They are not set here; add them if you need them.
- The server listens on `0.0.0.0:9998` and is started with `-c /opt/tika/tika-config.json`.

## Using it

- Port 9998; `GET /tika` is the readiness check. No `HEALTHCHECK`, and no curl inside, so use an external probe.
- `JAVA_TOOL_OPTIONS` (for example `-XX:MaxRAMPercentage=40`) still works.

## Security exceptions

None: there is no `.trivyignore`.
