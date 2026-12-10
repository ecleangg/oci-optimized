# oci-optimized

Size-, startup- and security-optimized OCI images for the software eclean runs, built from upstream sources.

Each image lives in `images/<name>/` with its Dockerfile, patches and tests, and is published to `ghcr.io/ecleangg/<name>` as `<upstream-version>-r<n>`. Images run as non-root, use minimal bases (scratch, distroless or Alpine) and must pass a measurement gate against upstream before release.
