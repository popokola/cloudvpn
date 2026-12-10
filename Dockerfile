FROM --platform=$BUILDPLATFORM golang:1.25-bookworm AS native

FROM native AS build
ARG TARGETOS
ARG TARGETARCH
WORKDIR /src
COPY go.mod ./
COPY backend/ ./backend/
RUN CGO_ENABLED=0 GOOS="$TARGETOS" GOARCH="$TARGETARCH" go build -trimpath -o /cloudvpn ./backend

FROM --platform=$BUILDPLATFORM debian:trixie-slim AS archive-keys

FROM native AS runtime-deps
ARG TARGETARCH
COPY --from=archive-keys --chmod=0644 /usr/share/keyrings/debian-archive-keyring.gpg /usr/share/keyrings/debian-archive-keyring.gpg
# Extract the target libraries with native tools so package setup never runs under emulation.
RUN set -eux; \
    dpkg --add-architecture "$TARGETARCH"; \
    test -s /etc/ssl/certs/ca-certificates.crt; \
    sed -i 's|http://deb.debian.org/|https://deb.debian.org/|g' /etc/apt/sources.list.d/debian.sources; \
    apt-get -o Acquire::Languages=none -o APT::Update::Error-Mode=any update; \
    mkdir -p /runtime/etc/ssl/certs /tmp/cloudvpn-debs; \
    cp /etc/ssl/certs/ca-certificates.crt /runtime/etc/ssl/certs/; \
    cd /tmp/cloudvpn-debs; \
    apt-get download "qrencode:$TARGETARCH" "libqrencode4:$TARGETARCH" "libpng16-16:$TARGETARCH"; \
    for package in ./*.deb; do dpkg-deb -x "$package" /runtime; done; \
    rm -rf /tmp/cloudvpn-debs /var/lib/apt/lists/*

FROM debian:bookworm-slim
COPY --from=runtime-deps /runtime/ /
COPY --from=build /cloudvpn /usr/local/bin/cloudvpn
ENV CLOUDVPN_ADDR=0.0.0.0:8080 CLOUDVPN_DIR=/data/cloudvpn
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=45s --retries=3 CMD ["/usr/local/bin/cloudvpn", "healthcheck"]
ENTRYPOINT ["/bin/sh", "-ec", "install -d -m 0700 -o 10001 -g 10001 \"$CLOUDVPN_DIR\"; exec setpriv --reuid=10001 --regid=10001 --clear-groups --no-new-privs /usr/local/bin/cloudvpn"]
