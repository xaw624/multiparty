# Compilación estática en Go puro (sin CGO).
FROM golang:1.26-alpine AS build

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /multiparty ./cmd/multiparty

# Imagen final mínima con certificados TLS para Google/YouTube, Spotify, iTunes y Deezer.
FROM alpine:3.21

RUN apk add --no-cache ca-certificates tzdata \
    && addgroup -g 1000 multiparty \
    && adduser -D -H -u 1000 -G multiparty -s /sbin/nologin -h /var/lib/multiparty multiparty \
    && mkdir -p /var/lib/multiparty/respaldos \
    && chown -R multiparty:multiparty /var/lib/multiparty

COPY --from=build /multiparty /usr/local/bin/multiparty

USER multiparty
WORKDIR /var/lib/multiparty

ENV MULTIPARTY_ADDR=:8080
ENV MULTIPARTY_DB=/var/lib/multiparty/multiparty.db

EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=5s --start-period=5s --retries=3 \
    CMD wget -qO- http://127.0.0.1:8080/healthz || exit 1

ENTRYPOINT ["/usr/local/bin/multiparty"]
