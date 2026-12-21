# syntax=docker/dockerfile:1
# solidtime on the upstream image plus env-exec and a queue worker. Upstream reads no secret from a file, so env-exec
# loads /run/secrets/app.env and execs upstream's own start-container, which keeps the entrypoint and command. The
# image's supervisord already runs the Octane server and, under WITH_SCHEDULER, the scheduler; the worker is one more
# program in the same file (WITH_QUEUE_WORKER=true, off by default like upstream's other programs), so the web server,
# the scheduler and the queue worker share one container and one storage directory, which imports and exports need.
FROM ghcr.io/ecleangg/env-exec:1.0.0-r3@sha256:d9e5432afb0f214b08a59950c8d60c16de60fb787bf5a6e1f4ab8d4341e165b5 AS env-exec

# upstream's supercronic (v0.2.51) is built with Go 1.27.3, which the CI gate refuses (six HIGH net/http and
# mime findings fixed in 1.27.5); the same release, built here with a fixed Go, replaces it.
FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine3.25@sha256:373193bcdbf03ded14f4fce730caddd5fd877bebf719d7829c50a75589e45c8d AS supercronic
ARG TARGETARCH
ENV CGO_ENABLED=0 GOARCH=$TARGETARCH
ADD https://github.com/aptible/supercronic/archive/refs/tags/v0.2.52.tar.gz /src.tgz
WORKDIR /src
RUN --mount=type=cache,target=/root/.cache/go-build --mount=type=cache,target=/go/pkg/mod \
    tar xzf /src.tgz --strip-components=1 \
 && go build -trimpath -buildvcs=false -ldflags "-w -buildid=" -o /out/supercronic .

FROM docker.io/solidtime/solidtime:0.25.0@sha256:0d88211a0ca44ace202127e6dc603fdba3a175a1f314771fe10e28608e06242f AS upstream
USER root
COPY --from=env-exec /env-exec /env-exec
COPY --from=supercronic /out/supercronic /usr/bin/supercronic
# The database is reached through pgdog (transaction mode), which refuses the DEALLOCATE of a server-side prepared
# statement that PDO sends when a statement closes; inside a transaction (every migration) that aborts it. Emulated
# prepares keep statements client-side. Upstream's pgsql connection has no env switch for it, so the option is added
# to that block of config/database.php (the build fails if upstream's file changes shape).
RUN sed -i "/^        'pgsql' => \[/,/^        \],/ s/^\( *\)'sslmode' => .*/&\n\1'options' => [PDO::ATTR_EMULATE_PREPARES => true],/" /var/www/html/config/database.php \
 && grep -c "ATTR_EMULATE_PREPARES" /var/www/html/config/database.php | grep -qx 1
# supervisord expands %(ENV_...)s in its files, so the variable must exist in every mode.
ENV WITH_QUEUE_WORKER=false
RUN cat >> /etc/supervisor/conf.d/supervisord.services.conf <<'CONF'

[program:queue-worker]
process_name = %(program_name)s_%(process_num)s
command = php %(ENV_ROOT)s/artisan queue:work --tries=3 --max-time=3600
user = %(ENV_USER)s
priority = 5
autostart = %(ENV_WITH_QUEUE_WORKER)s
autorestart = true
stopasgroup = true
killasgroup = true
stopwaitsecs = 35
stdout_logfile = /dev/stdout
stdout_logfile_maxbytes = 0
stderr_logfile = /dev/stderr
stderr_logfile_maxbytes = 0
CONF
USER laravel
ENTRYPOINT ["/env-exec", "start-container"]
