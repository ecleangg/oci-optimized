# syntax=docker/dockerfile:1
# Bugsink (PolyForm Shield 1.0.0; LICENSE shipped in /licenses) from the PyPI wheel on distroless Python: SQLite only (no mysqlclient, no psycopg), no ee/ (proprietary
# license), bytecode and static files built here, no shell (start.py replaces monofy), writes only under /data.
# Started through env-exec so SECRET_KEY and the other settings can come from /run/secrets/app.env.
FROM ghcr.io/ecleangg/env-exec:1.0.0-r3@sha256:d9e5432afb0f214b08a59950c8d60c16de60fb787bf5a6e1f4ab8d4341e165b5 AS env-exec

# The builder's Python minor must match the distroless one (3.13). Built for the target platform, not BUILDPLATFORM:
# collectstatic runs the app, which needs the native wheels (zlib-rust, brotli-rs) to import.
FROM python:3.13-slim-trixie@sha256:168d3a5d10f2152f8e8d77b6843ac82c22a846cfefeef7afdf9aa630404e82a7 AS build
ARG VERSION SOURCE_DATE_EPOCH=0
ENV PIP_DISABLE_PIP_VERSION_CHECK=1 PYTHONDONTWRITEBYTECODE=1 PYTHONPATH=/app/site:/app \
    DJANGO_SETTINGS_MODULE=bugsink_conf SOURCE_DATE_EPOCH=${SOURCE_DATE_EPOCH}
WORKDIR /app
COPY conf-extra.py start.py requirements.txt /src/
COPY patches /src/patches
# patch(1) for patches/: a hunk that no longer applies exactly fails the build.
RUN apt-get update && apt-get install -y --no-install-recommends patch && rm -rf /var/lib/apt/lists/*

# requirements.txt pins bugsink (== image.yml version) and every dependency by hash (Scorecard Pinned-Dependencies).
RUN --mount=type=cache,target=/root/.cache/pip \
    pip install --no-compile --only-binary=:all: --require-hashes --no-deps --target site -r /src/requirements.txt \
 && test "$(sed -n 's/^Version: //p' site/bugsink-*.dist-info/METADATA)" = "${VERSION:?}" \
 # ee/ is proprietary: leave it out entirely (nothing outside ee/ and settings/personal/hosted.py imports it).
 && mkdir -p /licenses/bugsink && cp site/bugsink-*.dist-info/licenses/LICENSE /licenses/bugsink/ \
 && cd site && for p in /src/patches/*.patch; do patch -p1 --forward --fuzz=0 --no-backup-if-mismatch < "$p" || exit 1; done \
 && rm -rf ee bugsink/settings/personal bin tailwind/app_template_v* django/contrib/gis \
 && find $(sed "/^ee$/d" bugsink-*.dist-info/top_level.txt) \( -name 'test_*.py' -o -name tests.py \) -delete \
 && find django -path '*/locale/*' -type d ! -path '*/locale/*/*' ! -name 'en*' -prune -exec rm -rf {} + \
 && cat bugsink/conf_templates/docker.py.template /src/conf-extra.py > /app/bugsink_conf.py \
 && cp /src/start.py /app/start.py \
 && COLLECTSTATIC=1 python -m django collectstatic --noinput > /dev/null \
 # Served from STATIC_ROOT only; drop the sources.
 && rm -rf static drf_spectacular_sidecar/static \
 && cd /app && python -m compileall -q -j0 --invalidation-mode unchecked-hash site bugsink_conf.py start.py \
 && mkdir -m 700 /data && chown -R 14237:14237 /data \
 && find /app /data -exec touch -h -d "@$SOURCE_DATE_EPOCH" {} +

FROM gcr.io/distroless/python3-debian13@sha256:d8a7b1a5a8bacc87574b8e37fafaa834f87acfca20ee2cbeddda6f4c8fa4764d
ENV PYTHONPATH=/app/site:/app PYTHONDONTWRITEBYTECODE=1 PYTHONUNBUFFERED=1 DJANGO_SETTINGS_MODULE=bugsink_conf PORT=8000
COPY --from=env-exec /env-exec /env-exec
COPY --from=build /app /app
COPY --from=build /licenses /licenses
COPY --from=build --chown=14237:14237 /data /data
WORKDIR /app
# 14237 is upstream's uid, so volumes written by the upstream image stay readable.
USER 14237:14237
VOLUME /data
EXPOSE 8000
ENTRYPOINT ["/env-exec", "/usr/bin/python3", "/app/start.py"]
