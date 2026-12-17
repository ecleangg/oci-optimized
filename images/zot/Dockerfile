# syntax=docker/dockerfile:1
# zot repacked: upstream's full build (sync, search, ui), unchanged, flattened onto scratch. Upstream's last
# two layers start with a "/" entry, which Proxmox VE's OCI import refuses ("illegal path \"/\" in layer"); a
# COPY writes layers without it. Same paths, entrypoint and command as upstream, so deployments keep theirs.
# Runs as root like upstream (infra sets the user); the nonroot 65532 entry stays in passwd, which Proxmox VE's
# container setup resolves. The binary is dynamic (glibc), so the whole filesystem comes along.
FROM ghcr.io/project-zot/zot-linux-amd64:v2.1.24@sha256:9988964dc3f76fed99ad9097d096724d2ebce996643de27fc3915c83491b5a91 AS upstream

FROM scratch
COPY --from=upstream / /
ENV SSL_CERT_FILE=/etc/ssl/certs/ca-certificates.crt
EXPOSE 5000
ENTRYPOINT ["/usr/local/bin/zot-linux-amd64"]
CMD ["serve", "/etc/zot/config.json"]
