# deploy/images/nezia-awg/Dockerfile — Nezia AmneziaWG 3.1 container (ADR-0007).
# Strictly AmneziaWG 3.1 Mode A (HeaderProtectionKey, S1-S4, I1 QUIC, RandomTrailers,
# DisableCookies, RekeyAfterTime) built from pinned upstream amneziawg-go + tools.
# Runs userspace amneziawg-go in foreground so real logs stream to `docker logs`.

FROM golang:1.26-alpine AS go-builder

ARG AWG_GO_TAG=v3.1.20261116
RUN apk add --no-cache git make
RUN git clone --depth 1 --branch "${AWG_GO_TAG}" https://github.com/amnezia-vpn/amneziawg-go.git /src \
    && cd /src \
    && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/amneziawg-go .

FROM alpine:3.21 AS tools-builder

ARG AWG_TOOLS_TAG=v3.1.20260812
RUN apk add --no-cache git make gcc musl-dev linux-headers bash
RUN git clone --depth 1 --branch "${AWG_TOOLS_TAG}" https://github.com/amnezia-vpn/amneziawg-tools.git /src \
    && cd /src/src \
    && make WITH_WGQUICK=yes WITH_SYSTEMDUNITS=no \
    && make install DESTDIR=/out WITH_WGQUICK=yes WITH_SYSTEMDUNITS=no

FROM alpine:3.21

ARG AWG_GO_TAG=v3.1.20261116
ARG AWG_TOOLS_TAG=v3.1.20260812

LABEL org.opencontainers.image.source="https://github.com/NeziaProject/nezia" \
      org.opencontainers.image.title="nezia-awg" \
      org.opencontainers.image.description="AmneziaWG 3.1 Mode A runtime (amneziawg-go + awg-tools)" \
      nezia.awg.go="${AWG_GO_TAG}" \
      nezia.awg.tools="${AWG_TOOLS_TAG}"

RUN apk add --no-cache bash iproute2 iptables ip6tables nftables procps-ng \
    && mkdir -p /opt/amnezia/awg /var/run/amneziawg /var/run/wireguard

COPY --from=go-builder /out/amneziawg-go /usr/local/bin/amneziawg-go
COPY --from=tools-builder /out/usr/bin/awg /usr/bin/awg
COPY --from=tools-builder /out/usr/bin/awg-quick /usr/bin/awg-quick
COPY deploy/images/nezia-awg/entrypoint.sh /usr/local/bin/entrypoint.sh

RUN chmod 0755 /usr/local/bin/amneziawg-go /usr/bin/awg /usr/bin/awg-quick /usr/local/bin/entrypoint.sh

ENV AWG_INTERFACE=awg0 \
    AWG_CONFIG=/opt/amnezia/awg/awg0.conf \
    AWG_MTU=1376 \
    LOG_LEVEL=info

ENTRYPOINT ["/usr/local/bin/entrypoint.sh"]
