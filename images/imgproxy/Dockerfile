# syntax=docker/dockerfile:1
# imgproxy repacked: the official image's Go binary and its custom-built libvips closure on distroless
# cc (glibc). Left out: Ubuntu, bash and the entrypoint script, AWS Lambda adapter, tcmalloc, the
# libvips development symlinks and the libraries the binary does not load. Started through env-exec so
# IMGPROXY_KEY, IMGPROXY_SALT and the S3 credentials can come from /run/secrets/app.env.
FROM ghcr.io/ecleangg/env-exec:1.0.0-r3@sha256:d9e5432afb0f214b08a59950c8d60c16de60fb787bf5a6e1f4ab8d4341e165b5 AS env-exec

FROM ghcr.io/imgproxy/imgproxy:v4.0.27@sha256:16085e1d720e75f90df61eb4beaadb02726f32204a827419d38ccdf4d79301c4 AS upstream
USER root
SHELL ["/bin/bash", "-c"]
# Copy exactly the libraries ldd resolves under /opt/imgproxy/lib, by soname. The system ones (libc,
# libm, libgcc_s, libstdc++) come from the distroless base.
RUN mkdir -p /out/lib /out/fonts \
 && mapfile -t libs < <(ldd /opt/imgproxy/bin/imgproxy | awk '$3 ~ "^/opt/imgproxy/lib/" {print $3}') \
 && cp -L --target-directory=/out/lib "${libs[@]}" /usr/local/lib/libjemalloc.so \
 && cp -a /etc/fonts /out/fonts.conf.d \
 && cp /usr/share/fonts/truetype/dejavu/DejaVuSans.ttf /usr/share/fonts/truetype/dejavu/DejaVuSans-Bold.ttf /out/fonts/

FROM gcr.io/distroless/cc-debian13:nonroot@sha256:147226966a55b5d45e282d5c504872f2b0abcc2ef2a3a7eba44f8e175f872bdd
COPY --from=env-exec /env-exec /env-exec
COPY --from=upstream /out/lib /opt/imgproxy/lib
COPY --from=upstream /opt/imgproxy/bin/imgproxy /usr/local/bin/imgproxy
COPY --from=upstream /out/fonts.conf.d /etc/fonts
COPY --from=upstream /out/fonts /usr/share/fonts/truetype/dejavu
# jemalloc is preloaded: upstream's IMGPROXY_MALLOC=jemalloc needs its bash entrypoint.
ENV LD_LIBRARY_PATH=/opt/imgproxy/lib \
    LD_PRELOAD=/opt/imgproxy/lib/libjemalloc.so \
    FONTCONFIG_PATH=/etc/fonts \
    VIPS_VECTOR=167772160 VIPS_WARNING=0 MALLOC_ARENA_MAX=2
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/env-exec", "/usr/local/bin/imgproxy"]
