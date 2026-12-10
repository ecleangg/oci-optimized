# syntax=docker/dockerfile:1
# solidtime on FrankenPHP (Laravel Octane worker mode), PHP 8.3, Postgres. The final stage is
# distroless cc: no shell, no apt, no supervisor, no supercronic, no node, no curl. start-container
# and healthcheck are PHP scripts (upstream's are shell + supervisord); see start-container.

# PHP dependencies. Composer only unpacks archives, so this runs on the build host.
FROM --platform=$BUILDPLATFORM composer:2@sha256:faffbcaa22e8687143d4d26d474105f78a9ab13cd2835e3292b52d2768d75e50 AS vendor
ARG VERSION
ADD https://github.com/solidtime-io/solidtime/archive/refs/tags/v${VERSION}.tar.gz /src.tgz
WORKDIR /app
RUN --mount=type=cache,target=/tmp/composer \
    tar xzf /src.tgz --strip-components=1 \
 && export COMPOSER_CACHE_DIR=/tmp/composer \
# Resolve for PHP 8.3 (the image's), not the PHP 8.4 this stage runs, so Symfony 8 stays out.
 && composer config platform.php 8.3.37 \
 && composer update --no-dev --classmap-authoritative --no-scripts --no-progress --no-interaction \
      --ignore-platform-req='ext-*' --ignore-platform-req='lib-*'

# Frontend assets; only public/build leaves this stage. Vite imports from vendor (Filament, Ziggy).
FROM --platform=$BUILDPLATFORM node:24-trixie-slim@sha256:dba4ec110a0d6a2f5c030319586a231e634325e344b80577e25f9cbf303aa6f7 AS web
WORKDIR /app
COPY --from=vendor /app /app
RUN --mount=type=cache,target=/root/.npm \
    npm ci --no-audit --no-fund && npm run build:api \
 && npm exec --workspace=@solidtime/ui -- vite build && npm run build

# The app with PHP and its libraries, laid out as the final filesystem under /out.
FROM dunglas/frankenphp:1.14-php8.3-trixie@sha256:5fcd6467b00292591b93d8ed8a6e9799732c7c596d738758b45be52f1f9e7593 AS php
# pdo_pgsql and redis are what production uses (Postgres, Valkey); gd, intl, zip and bcmath are
# required by Filament and the spreadsheet export; pcntl by Horizon and the scheduler loop. Upstream
# also ships mysql, ldap, kafka, ffi, bz2, apcu, exif and vim, git, curl, supervisor.
# gd is built here with only JPEG and PNG: the packaged one links AVIF, WebP and FreeType (30 MB of
# codecs the spreadsheet export never uses).
RUN --mount=type=cache,target=/var/cache/apt,sharing=locked \
    --mount=type=cache,target=/var/lib/apt,sharing=locked \
    apt-get update && apt-get install -y --no-install-recommends libjpeg62-turbo-dev libpng-dev \
 && docker-php-ext-configure gd --with-jpeg && docker-php-ext-install -j"$(nproc)" gd \
 && install-php-extensions bcmath intl pcntl pdo_pgsql redis zip
COPY --from=vendor /app /var/www/html
COPY --from=web /app/public/build /var/www/html/public/build
WORKDIR /var/www/html
# Build-time work: package discovery and the route, view, event and Filament caches (a dummy
# environment; the config cache depends on the real one and is rebuilt at start). Then drop what
# the app never reads at run time.
RUN cp vendor/laravel/octane/src/Commands/stubs/frankenphp-worker.php public/ \
 && mkdir -p storage/framework/views storage/app/public bootstrap/cache bootstrap/views \
 && export APP_ENV=production APP_KEY=base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA= \
      VIEW_COMPILED_PATH=/var/www/html/bootstrap/views \
 && php artisan package:discover --ansi \
 && php artisan storage:link \
 && php artisan optimize \
 && php artisan config:clear \
 && rm -rf resources/js resources/css resources/testfiles tests e2e docs docker playwright* extensions/*/node_modules \
      *.md *.js *.mjs *.ts *.xml *.neon *.yml package*.json tsconfig.json jsconfig.json components.json openapi.json \
      composer.lock database/factories storage/framework/views/* \
 && find vendor public \( -type f -name '*.map' -o -type d \( -name tests -o -name Tests -o -name docs \) \) -prune -exec rm -rf {} + \
 && find vendor -type f \( -iname '*.md' -o -name 'phpunit*' \) -delete \
 && find vendor/aws/aws-sdk-php/src -mindepth 2 -maxdepth 2 -name '*Client.php' ! -path '*/S3/*' ! -path '*/Sts/*' ! -path '*/Sso*/*' ! -path '*/Signin/*' -printf '%h\0' | xargs -0 rm -rf \
 && find vendor/aws/aws-sdk-php/src/data -mindepth 1 -maxdepth 1 -type d ! -name s3 ! -name sts ! -name sso ! -name sso-oidc ! -name signin -exec rm -rf {} +
RUN <<'EOF'
set -eu
out=/out lib=/usr/local/lib/php/extensions
mkdir -p $out/usr/local/bin $out/usr/local/lib/php $out/usr/local/etc/php $out/usr/lib
cp /usr/local/bin/frankenphp /usr/local/bin/php $out/usr/local/bin/
cp -L /usr/local/lib/libphp.so /usr/local/lib/libwatcher-c.so.0 $out/usr/local/lib/
cp -a $lib $out/usr/local/lib/php/
cp -a /usr/local/etc/php/conf.d $out/usr/local/etc/php/
mv /var/www/html /stage
# Shared libraries the binaries and extensions link, except glibc and libstdc++ (in the base).
ldd /usr/local/bin/frankenphp /usr/local/bin/php $lib/*/*.so | awk '$2 == "=>" {print $3}' | sort -u \
  | grep -v -E '/(libc|libm|libdl|libpthread|librt|libresolv|libutil|libgcc_s|libstdc\+\+)\.so|/usr/local/lib/' \
  | while read -r l; do p=${l#/usr}; p=${p#/lib/}; mkdir -p "$out/usr/lib/${p%/*}"; cp -L "$l" "$out/usr/lib/$p"; done
EOF

FROM gcr.io/distroless/cc-debian13@sha256:d3060f1f46d2e4b2e11b5dfc1244df4402ec9f3e3cc2ecca5eae6bd1ee76890a
COPY --from=php /out/ /
COPY --from=php --chown=1000:1000 /stage /var/www/html
COPY --chmod=755 start-container healthcheck /usr/local/bin/
COPY php.ini /usr/local/etc/php/conf.d/99-solidtime.ini
COPY Caddyfile /etc/frankenphp/Caddyfile
ENV APP_ENV=production OCTANE_SERVER=frankenphp LANG=C.UTF-8 TZ=UTC \
    VIEW_COMPILED_PATH=/var/www/html/bootstrap/views \
    LD_LIBRARY_PATH=/usr/local/lib XDG_CONFIG_HOME=/tmp/config XDG_DATA_HOME=/tmp/data
WORKDIR /var/www/html
EXPOSE 8000
USER 1000:1000
ENTRYPOINT ["/usr/local/bin/start-container"]
