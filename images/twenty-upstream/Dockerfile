# syntax=docker/dockerfile:1
# Twenty on the upstream image plus env-exec: upstream reads no secret from a file, so env-exec loads
# /run/secrets/app.env and hands the environment to upstream's own entrypoint (/app/entrypoint.sh: database setup and
# upgrade, cron registration) and command, which are kept as upstream sets them. The worker runs the same image with
# `/env-exec node dist/queue-worker/queue-worker` as its command. Runs as upstream's node user (1000).
# Two fixes for findings the CI gate refuses, both with upstream's own files: the Alpine packages with a fix are
# upgraded, and the nested tar 7.5.24 of e2b (the code-interpreter SDK, unused here) is replaced by the tar 8.0.5
# already installed at the top level.
FROM ghcr.io/ecleangg/env-exec:1.0.0-r3@sha256:d9e5432afb0f214b08a59950c8d60c16de60fb787bf5a6e1f4ab8d4341e165b5 AS env-exec

FROM docker.io/twentycrm/twenty:v2.74.0@sha256:b31a8ac3a15595c615ba304750915e8750f1566abd13e7361c5e6fa2066ba170 AS upstream
USER root
RUN apk upgrade --no-cache \
 && rm -rf /app/node_modules/e2b/node_modules/tar \
 && cp -a /app/node_modules/tar /app/node_modules/e2b/node_modules/tar
COPY --from=env-exec /env-exec /env-exec
USER 1000:1000
# Setting ENTRYPOINT clears the inherited CMD, so upstream's is repeated.
ENTRYPOINT ["/env-exec", "/app/entrypoint.sh"]
CMD ["node", "dist/main"]
