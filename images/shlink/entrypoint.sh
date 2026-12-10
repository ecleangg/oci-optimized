#!/bin/sh
# Upstream's docker-entrypoint.sh: install and migrate, then serve with RoadRunner.
set -e

cd /etc/shlink
mkdir -p data/cache data/locks data/log data/proxies data/temp-geolite

flags="--no-interaction --clear-db-cache"

# Read through Shlink so its _FILE fallback applies.
geolite_license_key=$(bin/cli env-var:read GEOLITE_LICENSE_KEY)
skip_initial_geolite_download=$(bin/cli env-var:read SKIP_INITIAL_GEOLITE_DOWNLOAD)
initial_api_key=$(bin/cli env-var:read INITIAL_API_KEY)

if [ -z "${geolite_license_key}" ] || [ "${skip_initial_geolite_download}" = "true" ]; then
  flags="${flags} --skip-download-geolite"
fi
if [ -n "${initial_api_key}" ]; then
  flags="${flags} --initial-api-key=${initial_api_key}"
fi

# shellcheck disable=SC2086 # flags is a word list
php vendor/bin/shlink-installer init ${flags}

exec rr serve -c config/roadrunner/.rr.yml
