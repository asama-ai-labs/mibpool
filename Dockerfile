# Build multi-stage image for mibpool (snmp_exporter is a Go module dependency).
FROM golang:1.27-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /mibpool ./cmd/mibpool

FROM quay.io/prometheus/busybox:latest
# OCI labels replace the deprecated MAINTAINER. The image config's legacy
# Author field is still inherited from the busybox base (The Prometheus Authors).
LABEL org.opencontainers.image.title="mibpool" \
      org.opencontainers.image.description="Normalized SNMP metrics for servers, switches and PDUs, built on prometheus/snmp_exporter" \
      org.opencontainers.image.source="https://github.com/asama-ai-labs/mibpool" \
      org.opencontainers.image.licenses="Apache-2.0" \
      org.opencontainers.image.vendor="Asama Inc." \
      org.opencontainers.image.authors="mibpool maintainers (see MAINTAINERS.md)"
COPY --from=build /mibpool /bin/mibpool
COPY deploy/snmp_inventory.yml deploy/snmp_telemetry.yml /etc/mibpool/
COPY deploy/normalize /etc/mibpool/normalize
USER nobody
EXPOSE 9116
ENTRYPOINT ["/bin/mibpool"]
CMD ["--web.listen-address=:9116", "--normalize.dir=/etc/mibpool/normalize"]
