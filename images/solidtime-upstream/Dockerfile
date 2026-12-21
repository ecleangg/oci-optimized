# syntax=docker/dockerfile:1
# solidtime on the upstream image plus env-exec and a queue worker. Upstream reads no secret from a file, so env-exec
# loads /run/secrets/app.env and execs upstream's own start-container, which keeps the entrypoint and command. The
# image's supervisord already runs the Octane server and, under WITH_SCHEDULER, the scheduler; the worker is one more
# program in the same file (WITH_QUEUE_WORKER=true, off by default like upstream's other programs), so the web server,
# the scheduler and the queue worker share one container and one storage directory, which imports and exports need.
FROM ghcr.io/ecleangg/env-exec:1.0.0-r3@sha256:d9e5432afb0f214b08a59950c8d60c16de60fb787bf5a6e1f4ab8d4341e165b5 AS env-exec

FROM docker.io/solidtime/solidtime:0.25.0@sha256:0d88211a0ca44ace202127e6dc603fdba3a175a1f314771fe10e28608e06242f AS upstream
USER root
COPY --from=env-exec /env-exec /env-exec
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
