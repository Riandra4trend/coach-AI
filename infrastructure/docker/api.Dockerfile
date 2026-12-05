FROM golang:1.26-alpine@sha256:8ac98ca534ac3f51e1f420a1dd2c15e74c75cfa0f23f3ad27eb5d7236c349a0c AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# The root package.json version, passed by compose. It is stamped into every binary, so the
# health endpoint and each log line name the build that is actually running.
ARG APP_VERSION=dev
ARG VERSION_SYMBOL=github.com/football-coach-ai/api/internal/version.Version
RUN ldflags="-X ${VERSION_SYMBOL}=${APP_VERSION}" \
 && CGO_ENABLED=0 go build -trimpath -ldflags "$ldflags" -o /out/api ./cmd/api \
 && CGO_ENABLED=0 go build -trimpath -ldflags "$ldflags" -o /out/worker ./cmd/worker \
 && CGO_ENABLED=0 go build -trimpath -ldflags "$ldflags" -o /out/migrate ./cmd/migrate \
 && CGO_ENABLED=0 go build -trimpath -ldflags "$ldflags" -o /out/seed ./cmd/seed \
 && CGO_ENABLED=0 go build -trimpath -ldflags "$ldflags" -o /out/knowledge-import ./cmd/knowledge-import

FROM alpine:3.22
ARG APP_VERSION=dev
LABEL org.opencontainers.image.version="${APP_VERSION}"
# poppler-utils provides pdftotext, which the worker uses for page-aware PDF extraction.
RUN apk add --no-cache ca-certificates tzdata poppler-utils wget \
 && adduser -D -u 10001 coach
WORKDIR /app
COPY --from=build /out/ /app/
COPY migrations /app/migrations
USER coach
EXPOSE 8080
CMD ["/app/api"]
