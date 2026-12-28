# gotenberg

[Gotenberg](https://github.com/gotenberg/gotenberg) 9.17.1 with Chromium and LibreOffice (Writer, Calc, Impress) on Debian 13 slim (glibc). Compared against `gotenberg/gotenberg:9.17.1`.

## Differences from upstream

- **Built from source.** Compiles only the full static `gotenberg` binary (`-trimpath`, stripped), omitting the Chromium-only and LibreOffice-only variants. Downloads `lok` with checksum verification.
- **Scoped LibreOffice.** Includes Writer, Calc, and Impress from `trixie-backports` (matching the LibreOfficeKit version `lok` expects), omitting Draw, Math, and hyphenation packs.
- **Scoped fonts and locales.** Ships Carlito, Caladea, Liberation, DejaVu core, and Noto Color Emoji, with Chromium locales limited to `en-US` and `sv`. Upstream's Tahoma, Comic Sans and Georgia stand-ins and its Caladea 1.002 are not added (Debian's Caladea stays). Omits Noto CJK, other Noto scripts, and URW fonts; other scripts may not render.
- **Pruned runtime.** Strips docs, man pages, extra locales, Mesa's LLVM rasterizer and `z3` (Chromium uses SwiftShader with GPU disabled), LibreOffice galleries/templates/wizards/dark icon themes, the Vulkan validation layer, most `gconv` modules, and icon themes.
- **Hardened surface.** Removes `apt` binaries, package state, and all setuid files.
- **Build-time metadata.** Writes version files to `/opt/gotenberg/versions` during the build instead of running upstream's `capture-version.sh`.
- **Defaults.** Matches upstream UID/GID (`1001`), `tini` entrypoint, `CMD ["gotenberg"]`, and port `3000`. OpenTelemetry exporters default to `none`.

## Usage

- Exposes port `3000`; health endpoint is `GET /health`.
- Keeps `curl` and `/bin/sh` so `sh -c 'curl .../health'` health checks continue working.

## Security exceptions

None (no `.trivyignore`).
