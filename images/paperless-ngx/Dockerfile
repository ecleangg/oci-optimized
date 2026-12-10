# syntax=docker/dockerfile:1
# Paperless-ngx on Debian slim without s6-overlay (start.py supervises the web server and the celery worker with
# its embedded beat), SQLite only (no database clients or drivers), OCR languages eng + swe only, no local
# embedding models (torch, sentence-transformers), bytecode and static files built here.

FROM scratch AS src
ARG VERSION
ADD https://github.com/paperless-ngx/paperless-ngx.git#v${VERSION} /

FROM --platform=$BUILDPLATFORM node:24-trixie-slim@sha256:dba4ec110a0d6a2f5c030319586a231e634325e344b80577e25f9cbf303aa6f7 AS frontend
WORKDIR /src/src-ui
COPY --from=src /src-ui ./
RUN --mount=type=cache,target=/root/.local/share/pnpm/store \
    corepack enable && pnpm install --frozen-lockfile \
 && ./node_modules/.bin/ng build --configuration production

# Built for the target platform: collectstatic and compilemessages run the app, which needs its native wheels.
FROM python:3.14-slim-trixie@sha256:38252129834048ebaf378a26f982717f92dc6328708291e8638eb3d9c5940e58 AS build
# renovate: datasource=docker depName=ghcr.io/astral-sh/uv
COPY --from=ghcr.io/astral-sh/uv:0.13.13@sha256:b22461f453ec935bce4a4c3f81f6a0b108868936a28d19ba268187a561bb27af /uv /usr/local/bin/uv
ARG SOURCE_DATE_EPOCH=0
ENV UV_LINK_MODE=copy UV_PYTHON_DOWNLOADS=never PYTHONDONTWRITEBYTECODE=1 SOURCE_DATE_EPOCH=${SOURCE_DATE_EPOCH} \
    PATH=/opt/venv/bin:$PATH
RUN --mount=type=cache,target=/var/cache/apt,sharing=locked --mount=type=cache,target=/var/lib/apt,sharing=locked \
    rm -f /etc/apt/apt.conf.d/docker-clean && apt-get update -q \
 && apt-get install -qy --no-install-recommends gettext libmagic1

WORKDIR /usr/src/paperless/src
COPY --from=src /pyproject.toml ./
# Newest versions the declared ranges allow (no lock file: the lock also pins the dev groups). Left out: the local
# embedding stack (torch, sentence-transformers and what only they pull in) and pytest; remote embeddings (openai,
# ollama) and everything else stay. No mariadb/postgres extras.
RUN --mount=type=cache,target=/root/.cache/uv \
    uv pip compile -q --no-header --no-annotate --extra webserver pyproject.toml -o /tmp/requirements.txt \
      --no-emit-package torch --no-emit-package sentence-transformers --no-emit-package llama-index-embeddings-huggingface \
      --no-emit-package transformers --no-emit-package tokenizers --no-emit-package safetensors \
      --no-emit-package huggingface-hub --no-emit-package hf-xet --no-emit-package sympy --no-emit-package mpmath \
      --no-emit-package networkx --no-emit-package kernels --no-emit-package pytest --no-emit-package pytest-asyncio \
      --no-emit-package iniconfig \
 && uv venv -q /opt/venv && uv pip install -q --no-deps --python /opt/venv/bin/python -r /tmp/requirements.txt

COPY --from=src /src ./
COPY --from=frontend /src/src/documents/static/frontend/ ./documents/static/frontend/
# Frontend builds for English and Swedish only; the other languages' builds are 500 MB.
RUN find documents/static/frontend -mindepth 1 -maxdepth 1 -type d ! -name en-US ! -name sv-SE -exec rm -rf {} + \
 && export PAPERLESS_SECRET_KEY=build-time-dummy && python manage.py collectstatic --clear --no-input -v0 \
 && python manage.py compilemessages -v0 \
 # Tests, sources of compiled catalogues and the collected frontend source are not needed at run time. Nor are the
 # SBOMs inside wheels' dist-info: Trivy reads their build-environment setuptools 70.3.0 as an installed package.
 && rm -rf documents/static paperless_testing conftest.py documents/tests */tests locale/*/LC_MESSAGES/*.po \
 && find /opt/venv -type d \( -name tests -o -name sboms \) -prune -exec rm -rf {} + \
 && python -m compileall -q -j0 --invalidation-mode unchecked-hash /opt/venv/lib /usr/src/paperless/src \
 && find /opt/venv /usr/src/paperless -exec touch -h -d "@$SOURCE_DATE_EPOCH" {} +

ARG JBIG2ENC_VERSION=0.32
ARG JBIG2ENC_SHA256=31e8b82bbe432f8066a8aa3f25b7641aaee476c71d1252e4dffa2dd83de5c930
ADD --checksum=sha256:${JBIG2ENC_SHA256} https://github.com/paperless-ngx/builder/releases/download/jbig2enc-trixie-v${JBIG2ENC_VERSION}/jbig2enc_${JBIG2ENC_VERSION}-1_amd64.deb /jbig2enc.deb

FROM python:3.14-slim-trixie@sha256:38252129834048ebaf378a26f982717f92dc6328708291e8638eb3d9c5940e58
ARG VERSION
LABEL org.opencontainers.image.licenses="GPL-3.0-only"
# No pip in the image (its vendored bom.cdx.json lists setuptools 70.3.0, which Trivy reports as installed).
# Runtime packages. OCR: tesseract with eng + swe (and osd, which OCRmyPDF needs for rotation), ghostscript,
# unpaper, pngquant, jbig2dec/jbig2enc, qpdf, poppler. fonts-liberation: text-file thumbnails; icc-profiles-free:
# PDF/A; libmagic1 + media-types: mime detection. Not installed: curl, gosu, gnupg, database clients.
RUN --mount=type=cache,target=/var/cache/apt,sharing=locked --mount=type=cache,target=/var/lib/apt,sharing=locked \
    --mount=from=build,source=/jbig2enc.deb,target=/jbig2enc.deb \
    rm -f /etc/apt/apt.conf.d/docker-clean && apt-get update -q \
 && apt-get install -qy --no-install-recommends /jbig2enc.deb \
      tesseract-ocr tesseract-ocr-eng tesseract-ocr-swe ghostscript unpaper pngquant jbig2dec qpdf poppler-utils \
      libmagic1 media-types fonts-liberation icc-profiles-free tzdata \
 && groupadd -g 1000 paperless && useradd -u 1000 -g 1000 -d /tmp -M -s /usr/sbin/nologin paperless \
 && rm -rf /usr/share/doc /usr/share/man /usr/share/info /usr/share/lintian /usr/share/locale /usr/share/bug \
      /var/log/* /usr/bin/apt* /usr/lib/apt \
      /usr/local/lib/python3.14/site-packages/pip* /usr/local/lib/python3.14/ensurepip /usr/local/bin/pip* \
 && find / -xdev -perm /6000 -type f -exec chmod a-s {} +

COPY --from=build /opt/venv /opt/venv
COPY --from=build --chown=1000:1000 /usr/src/paperless /usr/src/paperless
COPY start.py /opt/start.py
COPY pngx-manage /usr/local/bin/pngx-manage
RUN python -m compileall -q --invalidation-mode unchecked-hash /opt/start.py \
 && for c in createsuperuser manage_superuser document_exporter document_importer document_index document_renamer \
      document_archiver document_thumbnails document_retagger document_create_classifier document_fuzzy_match \
      document_sanity_checker document_llmindex mail_fetcher prune_audit_logs; do ln -s pngx-manage "/usr/local/bin/$c"; done \
 && mkdir -p /usr/src/paperless/data /usr/src/paperless/media /usr/src/paperless/consume /usr/src/paperless/export \
 && chown 1000:1000 /usr/src/paperless/data /usr/src/paperless/media /usr/src/paperless/consume /usr/src/paperless/export

# Writes go to the four volumes and /tmp (HOME, scratch, fontconfig cache); the root filesystem can be read-only.
ENV PATH=/opt/venv/bin:$PATH VIRTUAL_ENV=/opt/venv HOME=/tmp XDG_CACHE_HOME=/tmp/.cache \
    PYTHONDONTWRITEBYTECODE=1 PYTHONUNBUFFERED=1 PNGX_CONTAINERIZED=1 \
    PYTHONWARNINGS="ignore:::django.http.response:517" PAPERLESS_STATICDIR=/usr/src/paperless/static
USER 1000:1000
WORKDIR /usr/src/paperless/src
VOLUME ["/usr/src/paperless/data", "/usr/src/paperless/media", "/usr/src/paperless/consume", "/usr/src/paperless/export"]
EXPOSE 8000
ENTRYPOINT ["python3", "/opt/start.py"]
