# syntax=docker/dockerfile:1
# Kept identical to ../postgres-upgrade/Dockerfile (same file; only the build arg OLD_MAJOR differs).
# PostgreSQL on Debian trixie (glibc and ICU must match the cluster's) with pgBackRest and the
# extensions PoWA and the apps use, all from the PostgreSQL project's apt repository. Not in
# the image: Patroni, JIT (postgresql-<major>-jit, LLVM), perl, python, postgresql-common, systemd,
# apt/dpkg tools and locales other than C.UTF-8 and en_US.UTF-8.
# A shell stays: archive_command, restore_command and the entrypoint run through /bin/sh.
# The packages are unpacked with dpkg instead of apt, so the perl/systemd/locales dependencies
# of postgresql-common never come in, and /var/lib/dpkg/status still lists everything for
# scanners. The final stage is one copy of the finished root filesystem.

# The repository's signing key, fetched on its own so gnupg stays out of the package build.
FROM debian:trixie-slim@sha256:8aa5a7bf5a1955bddbe7d74fcdd0b91ab30e74362a8b73af672b0481b35b44a0 AS key
RUN --mount=type=cache,target=/var/cache/apt,id=oci-postgres-apt,sharing=locked \
    --mount=type=cache,target=/var/lib/apt,id=oci-postgres-lists,sharing=locked <<'EOT'
#!/usr/bin/env bash
set -euo pipefail
export DEBIAN_FRONTEND=noninteractive
rm -f /etc/apt/apt.conf.d/docker-clean
apt-get update -qq
apt-get install -qq -y --no-install-recommends ca-certificates dirmngr gnupg > /dev/null
# PostgreSQL Debian Repository signing key (apt.postgresql.org), pinned by fingerprint.
export GNUPGHOME=/tmp/gnupg
mkdir -m 700 "$GNUPGHOME"
gpg --batch --keyserver hkps://keyserver.ubuntu.com --recv-keys B97B0AFCAA1A47F044F244A07FCC7D46ACCC4CF8
gpg --batch --export B97B0AFCAA1A47F044F244A07FCC7D46ACCC4CF8 > /pgdg.gpg
EOT

FROM debian:trixie-slim@sha256:8aa5a7bf5a1955bddbe7d74fcdd0b91ab30e74362a8b73af672b0481b35b44a0 AS debs
# VERSION is the PostgreSQL release from image.yml (19.0): its major picks the packages.
ARG VERSION
# Set (18) by the postgres-upgrade image: also ships that major's server and extensions under
# /usr/lib/postgresql/<major>, as the old side of pg_upgrade --link. Empty here.
ARG OLD_MAJOR=
# pgBackRest must be the same version on every node.
# renovate: datasource=github-releases depName=pgbackrest/pgbackrest extractVersion=^release/(?<version>.+)$
ARG PGBACKREST_VERSION=2.60.1
# renovate: datasource=github-releases depName=pgvector/pgvector extractVersion=^v(?<version>.+)$
ARG PGVECTOR_VERSION=0.8.7
COPY --from=key /pgdg.gpg /etc/apt/keyrings/pgdg.gpg
RUN --mount=type=cache,target=/var/cache/apt,id=oci-postgres-apt,sharing=locked \
    --mount=type=cache,target=/var/lib/apt,id=oci-postgres-lists,sharing=locked <<'EOT'
#!/usr/bin/env bash
set -euo pipefail
export DEBIAN_FRONTEND=noninteractive
rm -f /etc/apt/apt.conf.d/docker-clean
apt-get update -qq
# Security updates newer than the pinned base image, applied by unpacking them over it below.
mkdir -p /dl-up/partial
apt-get dist-upgrade -qq -y --no-install-recommends --download-only -o Dir::Cache::archives=/dl-up
# ca-certificates and locales are only here to produce the CA bundle and the en_US locale.
apt-get install -qq -y --no-install-recommends ca-certificates locales > /dev/null
echo 'deb [signed-by=/etc/apt/keyrings/pgdg.gpg] https://apt.postgresql.org/pub/repos/apt trixie-pgdg main' \
  > /etc/apt/sources.list.d/pgdg.list
apt-get update -qq
pg="${VERSION%%.*}"
# Into its own directory: the shared cache mount may hold packages of other builds.
mkdir -p /dl/partial
pkgs=("postgresql-$pg=$VERSION-*" "postgresql-client-$pg=$VERSION-*" "pgbackrest=$PGBACKREST_VERSION-*"
  "postgresql-$pg-pgvector=$PGVECTOR_VERSION-*")
for m in "$pg" ${OLD_MAJOR:+"$OLD_MAJOR"}; do
  pkgs+=("postgresql-$m-powa" "postgresql-$m-pg-qualstats" "postgresql-$m-pg-stat-kcache"
    "postgresql-$m-pg-wait-sampling" "postgresql-$m-pg-track-settings" "postgresql-$m-hypopg")
done
[[ -z ${OLD_MAJOR:-} ]] || pkgs+=("postgresql-$OLD_MAJOR" "postgresql-$OLD_MAJOR-pgvector")
apt-get install -qq -y --no-install-recommends --download-only -o Dir::Cache::archives=/dl "${pkgs[@]}"
mkdir /debs
shopt -s extglob nullglob
cp /dl-up/*.deb /debs/
cd /dl
for f in *.deb; do
  # Already fetched as an update.
  compgen -G "/dl-up/${f%%_*}_*" > /dev/null && continue
  case $f in
    # Pulled in by postgresql-common and systemd, or already in the base image.
    @(perl|perl-modules-5.40|libperl5.40|libjson-perl|libgdbm6t64|libgdbm-compat4t64|libtext-charwidth-perl|libtext-wrapi18n-perl|netbase|systemd|libsystemd-shared|libapparmor1|procps|libproc2-0|postgresql-common|postgresql-client-common|ssl-cert|sensible-utils|ucf|locales|libc-l10n|libc6|libc-bin)_*) ;;
    *) cp "$f" /debs/ ;;
  esac
done
# Only the locales a data directory could name: C.UTF-8 is in glibc, en_US.UTF-8 is what the
# official image's clusters use for their libc settings.
localedef --no-archive -i en_US -c -f UTF-8 en_US.UTF-8
EOT

# The root filesystem: the slim base, the packages, and nothing that is not needed to run.
FROM debian:trixie-slim@sha256:8aa5a7bf5a1955bddbe7d74fcdd0b91ab30e74362a8b73af672b0481b35b44a0 AS rootfs
ARG VERSION
ARG OLD_MAJOR=
COPY --from=debs /etc/ssl/certs /etc/ssl/certs
COPY --from=debs /usr/share/ca-certificates /usr/share/ca-certificates
COPY --from=debs /usr/lib/locale/en_US.utf8 /usr/lib/locale/en_US.utf8
COPY docker-entrypoint.sh /usr/local/bin/docker-entrypoint.sh
RUN --mount=type=bind,from=debs,source=/debs,target=/debs <<'EOT'
#!/usr/bin/env bash
set -euo pipefail
# The postgresql and pgbackrest postinst scripts only call postgresql-common (cluster creation,
# wrappers, users), which is not installed: unpack, drop them, then configure.
dpkg --unpack --force-depends /debs/*.deb
rm -f /var/lib/dpkg/info/{postgresql-*,pgbackrest}.postinst
dpkg --configure --pending --force-depends

pg="${VERSION%%.*}"
# Listen on every address, as the official image does (access is pg_hba.conf's job).
for m in "$pg" ${OLD_MAJOR:+"$OLD_MAJOR"}; do
  sed -ri "s!^#?(listen_addresses)\s*=\s*\S+.*!\1 = '*'!" /usr/share/postgresql/"$m"/postgresql.conf.sample
done
ln -s "/usr/lib/postgresql/$pg/bin/"* /usr/local/bin/

# postgres: uid/gid 999 like the official image.
echo 'postgres:x:999:' >> /etc/group
echo 'postgres:x:999:999::/var/lib/postgresql:/bin/sh' >> /etc/passwd
install -d -o 999 -g 999 -m 1777 /var/lib/postgresql
install -d -o 999 -g 999 -m 2775 /var/run/postgresql

# No package manager, perl or setuid files. dpkg's status database stays for scanners.
rm -rf /usr/bin/apt* /usr/lib/apt /etc/apt /usr/bin/dpkg* /usr/bin/perl* /usr/sbin/dpkg* \
  /usr/share/doc /usr/share/man /usr/share/info /usr/share/lintian /usr/share/bug \
  /usr/share/bash-completion /usr/share/perl5 /usr/share/locale /usr/share/postgresql/*/man \
  /usr/lib/postgresql/*/lib/bitcode \
  /var/cache/* /var/log/* /var/lib/apt /tmp/*
find / -xdev -type f -perm /6000 -exec chmod a-s {} +
EOT

FROM scratch
COPY --from=rootfs / /
ARG VERSION
ENV LANG=C.UTF-8 PGDATA=/var/lib/postgresql/data
# Fast shutdown on docker stop, as the official image does.
STOPSIGNAL SIGINT
EXPOSE 5432
USER 999:999
ENTRYPOINT ["docker-entrypoint.sh"]
CMD ["postgres"]
