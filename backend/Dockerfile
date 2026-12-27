# Build from repository root:
#   docker build -f backend/Dockerfile .
FROM golang:1.27-alpine AS builder

WORKDIR /app

COPY backend/go.mod backend/go.sum ./
COPY backend/*.go ./

RUN apk --no-cache upgrade && \
    go mod download && \
    go mod verify && \
    go mod tidy

RUN CGO_ENABLED=0 GOOS=linux go build -a -installsuffix cgo -o backend .

FROM alpine:3.23

# hadolint ignore=DL3018
RUN apk --no-cache upgrade && apk --no-cache add ca-certificates wget postgresql-client
# A real browser for the security tests of a web page. Off by default: it adds about 600 MB to the image and needs
# about 1 GB more memory while a test runs. To turn it on, build with WITH_BROWSER=true and set
# CHECK_BROWSER_PATH=/usr/bin/chromium-browser on the server.
ARG WITH_BROWSER=false
# hadolint ignore=DL3018
RUN if [ "$WITH_BROWSER" = "true" ]; then apk --no-cache add chromium; fi
RUN addgroup -S app && adduser -S -G app app

WORKDIR /app

# Default to production so a missing Railway APP_ENV cannot fall back to local
# via a baked config/.env. Compose/local can still override via env_file.
ENV PORT=8080 \
    DB_SSLROOTCERT=/app/certs/prod-ca-2021.crt \
    APP_ENV=production

COPY --from=builder --chown=app:app /app/backend .
# Never bake config/.env (secrets + APP_ENV=local) into the image. Supply runtime
# env via Railway / K8s / compose env_file instead.
COPY --chown=app:app config/.env.example /app/config/.env.example
COPY --chown=app:app config/README.md /app/config/README.md
COPY --chown=app:app config/prod-ca-2021.crt /app/certs/prod-ca-2021.crt

USER app
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=10s --start-period=10s --retries=3 \
  CMD wget --quiet --tries=1 --spider http://localhost:8080/health || exit 1
CMD ["./backend"]
