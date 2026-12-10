# syntax=docker/dockerfile:1
# imgproxy repacked: the official image's Go binary and its custom-built libvips closure on distroless
# cc (glibc). Left out: Ubuntu, bash and the entrypoint script, AWS Lambda adapter, tcmalloc, the
# libvips development symlinks and the libraries the binary does not load.
# The digest pins the multi-arch index of v${VERSION}; a version bump without a new digest fails.
ARG VERSION
FROM ghcr.io/imgproxy/imgproxy:v${VERSION}@sha256:16085e1d720e75f90df61eb4beaadb02726f32204a827419d38ccdf4d79301c4 AS up
USER root
SHELL ["/bin/bash", "-c"]
# Copy exactly the libraries ldd resolves under /opt/imgproxy/lib, by soname. The system ones (libc,
# libm, libgcc_s, libstdc++) come from the distroless base.
RUN mkdir -p /out/lib /out/fonts \
 && mapfile -t libs < <(ldd /opt/imgproxy/bin/imgproxy | awk '$3 ~ "^/opt/imgproxy/lib/" {print $3}') \
 && cp -L --target-directory=/out/lib "${libs[@]}" /usr/local/lib/libjemalloc.so \
 && cp -a /etc/fonts /out/fonts.conf.d \
 && cp /usr/share/fonts/truetype/dejavu/DejaVuSans.ttf /usr/share/fonts/truetype/dejavu/DejaVuSans-Bold.ttf /out/fonts/

FROM gcr.io/distroless/cc-debian13:nonroot@sha256:d3060f1f46d2e4b2e11b5dfc1244df4402ec9f3e3cc2ecca5eae6bd1ee76890a
COPY --from=up /out/lib /opt/imgproxy/lib
COPY --from=up /opt/imgproxy/bin/imgproxy /usr/local/bin/imgproxy
COPY --from=up /out/fonts.conf.d /etc/fonts
COPY --from=up /out/fonts /usr/share/fonts/truetype/dejavu
# jemalloc is preloaded: upstream's IMGPROXY_MALLOC=jemalloc needs its bash entrypoint.
ENV LD_LIBRARY_PATH=/opt/imgproxy/lib \
    LD_PRELOAD=/opt/imgproxy/lib/libjemalloc.so \
    FONTCONFIG_PATH=/etc/fonts \
    VIPS_VECTOR=167772160 VIPS_WARNING=0 MALLOC_ARENA_MAX=2
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["imgproxy"]
