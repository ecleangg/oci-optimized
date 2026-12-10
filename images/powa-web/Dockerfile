# syntax=docker/dockerfile:1
# powa-web on musl Python. psycopg2 is built against libpq here, so libpq shares libssl/libcrypto
# with Python's ssl module instead of psycopg2-binary bundling its own copies. The final image is a
# bare rootfs: no shell, no apk, no pip.
FROM python:3.13-alpine@sha256:758d04216452bb905dc25d2c34792b88c111eb4306b754a4cabb655293fca8a5 AS build
ARG VERSION
# renovate: datasource=pypi depName=psycopg2
ARG PSYCOPG2=2.9.11
ENV PIP_DISABLE_PIP_VERSION_CHECK=1 PIP_ROOT_USER_ACTION=ignore
RUN --mount=type=cache,target=/etc/apk/cache \
    apk add build-base libpq-dev
# SQLAlchemy 1.x: powa-web does not support 2.x (the upstream image pins it the same way).
RUN --mount=type=cache,target=/root/.cache/pip \
    pip install "powa-web==${VERSION}" "psycopg2==${PSYCOPG2}" "sqlalchemy<2"

# The runtime rootfs: Python without pip, tests and unused extension modules, plus the shared
# libraries it loads. Bytecode stays in place (pip compiled it) because the root is read-only.
WORKDIR /rootfs
RUN set -eux; \
    mkdir -p usr/local/bin usr/local/lib usr/lib lib etc; \
    cp -a /usr/local/bin/python3.13 /usr/local/bin/powa-web usr/local/bin/; \
    ln -s python3.13 usr/local/bin/python3; \
    cp -a /usr/local/lib/libpython3.13.so.1.0 /usr/local/lib/python3.13 usr/local/lib/; \
    cp -a /lib/ld-musl-*.so.1 lib/; \
    cp -a /usr/lib/libz.so.1* usr/lib/; \
    cp -a /usr/lib/libpq.so.5* /usr/lib/libssl.so.3 /usr/lib/libcrypto.so.3 usr/lib/; \
    cd usr/local/lib/python3.13; \
    rm -rf ensurepip idlelib tkinter turtledemo turtle.py test pydoc_data lib2to3 config-3.13* \
           site-packages/pip* site-packages/setuptools* site-packages/wheel* \
           site-packages/pkg_resources site-packages/_distutils_hack site-packages/distutils-precedence.pth \
           lib-dynload/_tkinter* lib-dynload/_curses* lib-dynload/_gdbm* lib-dynload/_dbm* \
           lib-dynload/_sqlite3* lib-dynload/readline* lib-dynload/_ctypes* lib-dynload/_lzma* \
           lib-dynload/_bz2* lib-dynload/*_test* lib-dynload/xxlimited*; \
    find . -type d \( -name tests -o -name test \) -prune -exec rm -rf {} +; \
    find /rootfs -name '*.so*' -type f -exec strip --strip-debug {} + 2>/dev/null || :; \
    python -m compileall -q -j0 . > /dev/null
COPY powa-web.conf etc/powa-web.conf

FROM scratch
COPY --from=build /rootfs /
ENV PATH=/usr/local/bin PYTHONDONTWRITEBYTECODE=1 PYTHONUNBUFFERED=1
USER 65534:65534
EXPOSE 8888
ENTRYPOINT ["powa-web"]
