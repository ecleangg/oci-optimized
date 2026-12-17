# syntax=docker/dockerfile:1
# zot repacked: upstream's full build (sync, search, ui), unchanged, flattened onto scratch. Upstream's last
# two layers start with a "/" entry, which Proxmox VE's OCI import refuses ("illegal path \"/\" in layer"); a
# COPY writes layers without it. Same paths, entrypoint and command as upstream, so deployments keep theirs.
# Runs as nonroot 65532 (upstream runs as root; infra sets the same uid), which passwd already has. The binary is
# dynamic (glibc), so the whole filesystem comes along.
FROM ghcr.io/project-zot/zot-linux-amd64:v2.1.24@sha256:9988964dc3f76fed99ad9097d096724d2ebce996643de27fc3915c83491b5a91 AS upstream

FROM scratch
COPY --from=upstream / /
# An empty directory the default config's storage (/var/lib/registry) can be created in by 65532.
COPY --from=upstream --chown=65532:65532 /home/nonroot /var/lib/registry
ENV SSL_CERT_FILE=/etc/ssl/certs/ca-certificates.crt
EXPOSE 5000
USER 65532:65532
ENTRYPOINT ["/usr/local/bin/zot-linux-amd64"]
CMD ["serve", "/etc/zot/config.json"]
