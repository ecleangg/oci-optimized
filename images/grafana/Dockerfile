# syntax=docker/dockerfile:1
# Grafana on the upstream distroless-slim image (static Go binary, no shell, uid 472) with the datasource
# plugins baked in. The slim image ships an empty data/plugins-bundled, so the core datasources the full image
# bundles there are absent; PostgreSQL is added below, pinned to the version the full 13.4.0 image bundles.
# The runtime has no internet egress, so nothing can be installed at start and the
# preinstall/plugin-admin paths are switched off. Plugins live in /usr/share/grafana/plugins-baked, not under
# /var/lib/grafana, which is a mounted data volume in deployment and would hide them. Zips are pinned by the
# sha256 grafana.com publishes for each version. Files are left exactly as shipped, including the other-OS
# backend binaries in the two VictoriaMetrics "any" zips: Grafana checks plugin signatures against
# MANIFEST.txt, and deleting a listed file makes the plugin "modified" (skipped at load).
FROM alpine:3.25@sha256:69447917796609cfd4bc55d0e4989e311549510ca3c5ee4eb768e25dce5f78bc AS plugins
ADD --checksum=sha256:042cfdf74a2cbc63a0ff884bbcc3cc1defe6093171a285916b09f5928452eab4 \
    https://grafana.com/api/plugins/victoriametrics-metrics-datasource/versions/1.0.3/download /zips/victoriametrics-metrics-datasource.zip
ADD --checksum=sha256:f2eb7cc22d034009448ea6a97e715391dabcbd54b146ebf110d3ba2322396bfa \
    https://grafana.com/api/plugins/victoriametrics-logs-datasource/versions/0.36.1/download /zips/victoriametrics-logs-datasource.zip
ADD --checksum=sha256:9960729a53c221cb4bead3e487d674ddaab1912ad7d59a69fd88145ef7202375 \
    "https://grafana.com/api/plugins/grafana-postgresql-datasource/versions/14.0.0/download?os=linux&arch=amd64" /zips/grafana-postgresql-datasource.zip
ADD --checksum=sha256:664b63f865010ae24fd7cc619b9338021ab0cc9e94ccfd538c4d96a18895784f \
    "https://grafana.com/api/plugins/grafana-clickhouse-datasource/versions/4.26.0/download?os=linux&arch=amd64" /zips/grafana-clickhouse-datasource.zip
ADD --checksum=sha256:b7d9e7219e26f655c9b03dc19c3d58bd2c4243c5b603956dab34c1c299c3cbe4 \
    "https://grafana.com/api/plugins/yesoreyeram-infinity-datasource/versions/4.1.9/download?os=linux&arch=amd64" /zips/yesoreyeram-infinity-datasource.zip
ADD --checksum=sha256:53ae108173187369a439ecae9d28d4fd8c85120d7cc86c54945bf3655b3e7bac \
    "https://grafana.com/api/plugins/grafana-github-datasource/versions/2.12.0/download?os=linux&arch=amd64" /zips/grafana-github-datasource.zip
ADD --checksum=sha256:9911483a7bf2dc9dd0019d8ca87d1101e3ee2c24ae95e221f8bdbf827b7151e8 \
    "https://grafana.com/api/plugins/jaeger/versions/13.0.9/download?os=linux&arch=amd64" /zips/jaeger.zip
ADD --checksum=sha256:58a3a574ce405f53223f531046519bab1a9cf2103b537eb22ec2680631d7d9bc \
    "https://grafana.com/api/plugins/grafana-pyroscope-datasource/versions/13.0.11/download?os=linux&arch=amd64" /zips/grafana-pyroscope-datasource.zip
RUN mkdir /out && for z in /zips/*.zip; do unzip -q "$z" -d /out; done \
 && chmod -R go-w,a+rX /out

FROM grafana/grafana:13.4.0-distroless-slim@sha256:c57432b41b1c8fb787dc05d2ce14b214a91a89d1876bc0b6175eb3578a4dd8da
COPY --from=plugins --chown=0:0 /out /usr/share/grafana/plugins-baked
# Offline by design: no plugin installs, update checks, usage reporting, news feed or Gravatar lookups.
ENV GF_PATHS_PLUGINS=/usr/share/grafana/plugins-baked \
    GF_PLUGINS_PREINSTALL_DISABLED=true \
    GF_PLUGINS_PLUGIN_ADMIN_ENABLED=false \
    GF_ANALYTICS_CHECK_FOR_UPDATES=false \
    GF_ANALYTICS_CHECK_FOR_PLUGIN_UPDATES=false \
    GF_ANALYTICS_REPORTING_ENABLED=false \
    GF_ANALYTICS_FEEDBACK_LINKS_ENABLED=false \
    GF_NEWS_NEWS_FEED_ENABLED=false \
    GF_SECURITY_DISABLE_GRAVATAR=true
# Same as upstream (472:0); repeated so the Dockerfile states it.
USER 472:0
