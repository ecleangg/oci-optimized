# syntax=docker/dockerfile:1
# HAProxy from the official source tarball on distroless cc (glibc), built like docker-library/haproxy
# (TARGET=linux-glibc, OpenSSL, PCRE2 with JIT, Prometheus exporter, getaddrinfo, pthread emulation).
# Left out: Lua (not used); QUIC/HTTP3 (no client-facing TLS listener; Cloudflare terminates HTTP/3);
# Debian, shell, apt, socat, the entrypoint script, errorfiles. Symbol table kept, frame pointers on.
FROM debian:trixie-slim@sha256:8aa5a7bf5a1955bddbe7d74fcdd0b91ab30e74362a8b73af672b0481b35b44a0 AS build
ARG VERSION
RUN --mount=type=cache,target=/var/cache/apt,sharing=locked --mount=type=cache,target=/var/lib/apt,sharing=locked \
    rm -f /etc/apt/apt.conf.d/docker-clean \
 && apt-get update \
 && apt-get install -y --no-install-recommends gcc libc6-dev libpcre2-dev libssl-dev make
# The 3.5 in the URL is the release series; the checksum is the one published for 3.5.0.
ADD --checksum=sha256:0b020ef39f9dc4eaa1e27bbb66c857666bbf0564530153fe4adf66fd62924d6c \
    https://www.haproxy.org/download/3.5/src/haproxy-${VERSION}.tar.gz /src.tgz
WORKDIR /src
SHELL ["/bin/bash", "-c"]
# DEBUG_CFLAGS replaces the default -g, so keep it. No strip: install-bin copies the binary as built.
RUN tar xzf /src.tgz --strip-components=1 \
 && opts=(TARGET=linux-glibc USE_GETADDRINFO=1 USE_OPENSSL=1 USE_PCRE2=1 USE_PCRE2_JIT=1 \
      USE_PROMEX=1 USE_PTHREAD_EMULATION=1 "DEBUG_CFLAGS=-g -fno-omit-frame-pointer") \
 && make -j"$(nproc)" all "${opts[@]}" \
 && make install-bin DESTDIR=/out "${opts[@]}" \
 && mkdir -p /out/lib \
 && cp -L /lib/x86_64-linux-gnu/libpcre2-8.so.0 /lib/x86_64-linux-gnu/libcrypt.so.1 /out/lib/

FROM gcr.io/distroless/cc-debian13@sha256:d3060f1f46d2e4b2e11b5dfc1244df4402ec9f3e3cc2ecca5eae6bd1ee76890a
COPY --from=build /out/usr/local/sbin/haproxy /usr/local/sbin/haproxy
# The rest of the ldd closure (libc, libssl3, libcrypto3, libz, libzstd) is in the base; build and base
# both carry OpenSSL 3.5.10-1~deb13u1 (same sizes), so they link the same soname.
COPY --from=build /out/lib/libpcre2-8.so.0 /out/lib/libcrypt.so.1 /usr/lib/x86_64-linux-gnu/
COPY haproxy.cfg /usr/local/etc/haproxy/haproxy.cfg
# SIGUSR1 is HAProxy's graceful stop; uid 99 owns the config and state datasets.
STOPSIGNAL SIGUSR1
USER 99:99
WORKDIR /var/lib/haproxy
EXPOSE 8080
ENTRYPOINT ["/usr/local/sbin/haproxy"]
# Master-worker, foreground: what upstream's docker-entrypoint.sh adds.
CMD ["-W", "-db", "-f", "/usr/local/etc/haproxy/haproxy.cfg"]
