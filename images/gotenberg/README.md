# gotenberg

Gotenberg 9.13.0 with Chromium and LibreOffice (writer, calc, impress) on Debian 13 slim, glibc (https://github.com/gotenberg/gotenberg). Compared with `gotenberg/gotenberg:9.13.0`.

## Differences from upstream

- The Go binary is built from the release source (static, `-trimpath`, stripped). Only the full `gotenberg` binary is built, not the chromium-only or libreoffice-only ones. `lok` is downloaded with its checksum verified.
- LibreOffice: writer, calc and impress only. No draw or math, no hyphenation packs. It comes from trixie-backports because `lok` is built against that LibreOfficeKit. Conversions of drawings or formulas are not supported.
- Fonts: Carlito, Caladea, Liberation, DejaVu core, Noto Color Emoji. No Noto CJK or other Noto scripts and no URW fonts, so Chinese, Japanese, Korean and many other scripts render as missing glyphs. The image targets English and Swedish.
- Pruned to save size: docs, man pages, locales, Mesa's LLVM rasteriser and z3 (Chromium uses its own SwiftShader with the GPU off), LibreOffice gallery, templates, wizards and dark icon themes, Chromium locales except en-US and sv, the Vulkan validation layer, most gconv modules and icon themes.
- No setuid files, no apt binaries or apt state.
- Version files are written at build time (`/opt/gotenberg/versions`), replacing upstream's `capture-version.sh`.
- Same as upstream: uid/gid 1001, tini entrypoint, `CMD ["gotenberg"]`, port 3000.
- OpenTelemetry exporters default to `none`.

## Using it

- Port 3000; health at `GET /health`.
- `curl` and the shell are still in the image so that `sh -c 'curl .../health'` health checks keep working.
- Configuration flags (such as `--*-idle-shutdown-timeout`) are those of upstream's gotenberg 9.

## Security exceptions

None: there is no `.trivyignore`.
