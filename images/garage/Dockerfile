# syntax=docker/dockerfile:1
# Garage repacked: upstream's static binary, unchanged, on scratch. Upstream's single layer starts with a
# "/" entry, which Proxmox VE's OCI import refuses ("illegal path \"/\" in layer"); a COPY writes a layer
# without it. Same file as upstream (/garage), so deployments keep their command. uid 999 as infra runs it
# (upstream runs as root; numeric, so no passwd entry is needed).
FROM docker.io/dxflrs/garage:v2.6.0@sha256:4b5a318fc9fe2fbec5d3af590eeafe05d83492e6411266fa0b9e215c20264013 AS upstream

FROM scratch
COPY --from=upstream /garage /garage
EXPOSE 3900 3901 3902 3903
USER 999:999
CMD ["/garage", "server"]
