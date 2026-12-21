# syntax=docker/dockerfile:1
# Twenty on the upstream image, unchanged, plus env-exec: upstream reads no secret from a file, so env-exec loads
# /run/secrets/app.env and hands the environment to upstream's own entrypoint (/app/entrypoint.sh: database setup and
# upgrade, cron registration) and command, which are kept as upstream sets them. The worker runs the same image with
# `/env-exec node dist/queue-worker/queue-worker` as its command. Runs as upstream's node user (1000).
FROM ghcr.io/ecleangg/env-exec:1.0.0-r3@sha256:d9e5432afb0f214b08a59950c8d60c16de60fb787bf5a6e1f4ab8d4341e165b5 AS env-exec

FROM docker.io/twentycrm/twenty:v2.74.0@sha256:b31a8ac3a15595c615ba304750915e8750f1566abd13e7361c5e6fa2066ba170 AS upstream
COPY --from=env-exec /env-exec /env-exec
# Setting ENTRYPOINT clears the inherited CMD, so upstream's is repeated.
ENTRYPOINT ["/env-exec", "/app/entrypoint.sh"]
CMD ["node", "dist/main"]
