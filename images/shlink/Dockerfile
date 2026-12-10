# syntax=docker/dockerfile:1
# Shlink with the RoadRunner runtime, SQLite and Postgres. PHP comes from Alpine's php85 packages
# installed into an empty root, so the final image has no apk, no package database and only the
# extensions Shlink uses (upstream also ships pdo_mysql, pdo_sqlsrv and msodbcsql).

# Shlink's PHP dependencies. Composer only unpacks archives, so this runs on the build host.
FROM --platform=$BUILDPLATFORM composer:2@sha256:faffbcaa22e8687143d4d26d474105f78a9ab13cd2835e3292b52d2768d75e50 AS app
ARG VERSION
ADD https://github.com/shlinkio/shlink/archive/refs/tags/v${VERSION}.tar.gz /src.tgz
WORKDIR /etc/shlink
RUN --mount=type=cache,target=/tmp/composer \
    tar xzf /src.tgz --strip-components=1 \
 && sed -i "s/%SHLINK_VERSION%/${VERSION}/g" module/Core/src/Config/Options/AppOptions.php \
 && COMPOSER_CACHE_DIR=/tmp/composer composer install --no-dev --prefer-dist --classmap-authoritative \
      --no-progress --no-interaction --ignore-platform-reqs \
 && rm -rf docker composer.* *.md *.xml *.yml Dockerfile data/* \
 && find vendor \( -type d \( -iname tests -o -iname test -o -iname docs \) -o -type f \( -iname '*.md' -o -iname 'phpunit*' -o -name composer.json \) \) -prune -exec rm -rf {} +

# RoadRunner, built for the target architecture (what `rr get` in upstream's image downloads).
FROM --platform=$BUILDPLATFORM alpine:3.24@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf AS rr
ARG TARGETARCH
# renovate: datasource=github-releases depName=roadrunner-server/roadrunner
ARG RR_VERSION=3.0.1
ADD https://github.com/roadrunner-server/roadrunner/releases/download/v${RR_VERSION}/roadrunner-${RR_VERSION}-linux-${TARGETARCH}.tar.gz /rr.tgz
RUN tar xzf /rr.tgz --strip-components=1 -C / "roadrunner-${RR_VERSION}-linux-${TARGETARCH}/rr" \
 && chmod 755 /rr

# The root filesystem. busybox stays: the entrypoint is a shell script and the health check uses
# wget. CA certificates are for the GeoLite2 download.
FROM alpine:3.24@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf AS root
RUN --mount=type=cache,target=/var/cache/apk \
    apk add --root /root.fs --initdb --no-scripts --update-cache --cache-dir /var/cache/apk --repositories-file /etc/apk/repositories --keys-dir /etc/apk/keys \
      alpine-baselayout-data busybox ca-certificates-bundle php85 php85-bcmath php85-calendar \
      php85-ctype php85-curl php85-iconv php85-intl php85-mbstring php85-openssl php85-pdo \
      php85-pdo_pgsql php85-pdo_sqlite php85-phar php85-posix php85-sockets php85-sqlite3 php85-tokenizer php85-zip \
 && chroot /root.fs /bin/busybox --install -s \
 && rm -rf /root.fs/lib/apk /root.fs/var/cache /root.fs/etc/apk /root.fs/usr/share/man \
    /root.fs/usr/share/doc /root.fs/usr/share/apk \
 && echo 'shlink:x:1001:1001::/etc/shlink:/sbin/nologin' >> /root.fs/etc/passwd \
 && echo 'shlink:x:1001:' >> /root.fs/etc/group

FROM scratch
COPY --from=root /root.fs/ /
COPY --from=rr /rr /usr/local/bin/rr
COPY --from=app --chown=1001:1001 /etc/shlink /etc/shlink
COPY php.ini /etc/php85/conf.d/99-shlink.ini
COPY entrypoint.sh /entrypoint.sh
WORKDIR /etc/shlink
ENV SHLINK_RUNTIME=rr LC_ALL=C
EXPOSE 8080
USER 1001:1001
ENTRYPOINT ["/bin/sh", "/entrypoint.sh"]
