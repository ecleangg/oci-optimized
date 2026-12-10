# paperless-ngx

[Paperless-ngx](https://github.com/paperless-ngx/paperless-ngx) 3.5.1 (document management, GPL-3.0) on
`python:3.14-slim-trixie`. Replaces `ghcr.io/paperless-ngx/paperless-ngx`. No patches to the application source.

## Differences from upstream

- SQLite only: no PostgreSQL or MariaDB drivers or clients. `PAPERLESS_DBHOST` and friends will not work.
- No s6-overlay. `/opt/start.py` is PID 1: it runs checks and migrations, creates the superuser if
  `PAPERLESS_ADMIN_USER` is set, then runs the web server (granian) and one celery worker with beat embedded. If
  either process dies the container exits, so rely on your restart policy. Fewer processes, less memory.
- `PAPERLESS_<NAME>_FILE` secrets are still read (re-implemented in `start.py`).
- OCR languages: English and Swedish only (plus `osd`). Other `PAPERLESS_OCR_LANGUAGE(S)` values will fail.
- UI languages: only en-US and sv-SE are built (the other builds are about 500 MB).
- No local embedding models (torch, sentence-transformers, transformers and dependencies). Remote embeddings
  (openai, ollama) still work; local huggingface embeddings do not.
- No pip, ensurepip, curl, gosu, gnupg, apt binaries, docs, man pages or locales. pip is removed because its
  vendored SBOM lists an old setuptools that Trivy reports as installed. Setuid bits are stripped.
- Bytecode, static files and message catalogues are built at image build time.
- uid/gid 1000 (user `paperless`). Writes go only to the four volumes and `/tmp`, so the root filesystem can be
  read-only. Management commands (`document_exporter`, `createsuperuser`, ...) are on PATH. The image still
  has a shell (Debian slim).
- Dependencies are resolved to the newest versions pyproject.toml allows (upstream's lock file is not used).

## Using it

- Port 8000. Volumes: `/usr/src/paperless/{data,media,consume,export}`. Needs Redis (`PAPERLESS_REDIS`).
- Set `PAPERLESS_SECRET_KEY` yourself.
- Existing PostgreSQL/MariaDB installs cannot move to this image without exporting (`document_exporter`) and
  importing into a fresh SQLite instance.
- Upstream's healthcheck uses curl; use an HTTP check on `/accounts/login/` from outside instead.
- Files in the volumes must be writable by uid/gid 1000.

## Security exceptions

None (no `.trivyignore`).

## Not determined

- Whether upstream's container-only options (e.g. `USERMAP_UID/GID`) are honoured: `start.py` does not handle
  them, so assume they are not.
