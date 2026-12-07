# ---- compilación ----
FROM golang:1.24-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/plataforma ./cmd/plataforma

# ---- imagen final ----
FROM alpine:3.21
RUN apk add --no-cache ffmpeg ca-certificates \
 && adduser -D -H -u 10001 app \
 && mkdir -p /data && chown app:app /data
COPY --from=build /out/plataforma /usr/local/bin/plataforma
USER app
ENV DATA_DIR=/data ADDR=:9098
VOLUME /data
EXPOSE 9098
HEALTHCHECK --interval=30s --timeout=5s CMD wget -qO- http://127.0.0.1:9098/healthz >/dev/null || exit 1
ENTRYPOINT ["plataforma"]
