# paperless-ngx

[Paperless-ngx](https://github.com/paperless-ngx/paperless-ngx) 3.5.1 (GPL-3.0) on `python:3.14-slim-trixie`. Replaces `ghcr.io/paperless-ngx/paperless-ngx` with no application source patches.

## Differences from upstream

- **SQLite only.** Omits PostgreSQL and MariaDB drivers and clients (`PAPERLESS_DBHOST` and related DB variables are unsupported).
- **No `s6-overlay`.** `/opt/start.py` runs as PID 1: it runs checks and migrations, creates the superuser when `PAPERLESS_ADMIN_USER` is set, and runs Granian alongside a single Celery worker with beat embedded. If either process exits, the container exits so your orchestrator's restart policy handles recovery.
- **Secrets support.** Re-implements `PAPERLESS_<NAME>_FILE` secret loading in `start.py`. Does not implement upstream container-only options such as `USERMAP_UID`/`USERMAP_GID`.
- **Scoped languages.** Includes OCR packs for English and Swedish only (plus `osd`) and builds only `en-US` and `sv-SE` UI locales (other locale builds add ~500 MB). Other `PAPERLESS_OCR_LANGUAGE(S)` values will fail.
- **No local embedding models.** Omits `torch`, `sentence-transformers`, and `transformers`. Remote embedding providers (OpenAI, Ollama) work; local Hugging Face embeddings do not.
- **Pruned runtime.** Removes `pip`, `ensurepip`, `curl`, `gosu`, `gnupg`, `apt` binaries, docs, man pages, extra locales, and setuid bits. Dependencies resolve to the latest versions allowed by `pyproject.toml`.
- **Build-time assets.** Precompiles Python bytecode, collects static files, and builds message catalogs during the image build.
- **Permissions and shell.** Runs as UID/GID `1000` (`paperless`). Writes only to the four volume paths and `/tmp`, allowing a read-only root filesystem. Management commands (`document_exporter`, `createsuperuser`, etc.) remain on `PATH`, and Debian slim's shell stays available.

## Usage

- Exposes port `8000`; mount volumes at `/usr/src/paperless/{data,media,consume,export}`.
- Requires Redis (`PAPERLESS_REDIS`) and `PAPERLESS_SECRET_KEY`.
- Files in mounted volumes must be writable by UID/GID `1000`.
- **Health check:** Probe `GET /accounts/login/` externally; `curl` is not installed.
- Existing PostgreSQL or MariaDB instances must be exported with `document_exporter` and imported into a fresh SQLite instance.

## Security exceptions

None (no `.trivyignore`).
