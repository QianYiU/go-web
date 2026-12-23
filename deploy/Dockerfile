# Set DEPS=vendored for a context prepared with go mod vendor.
ARG DEPS=download
FROM golang:1.25.12-alpine AS base
WORKDIR /src
COPY go.mod go.sum ./

FROM base AS download
RUN go mod download

FROM base AS vendored
COPY vendor/ ./vendor/
ENV GOPROXY=off

FROM ${DEPS} AS build
COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY openapi/ ./openapi/
COPY db/migrations/ ./db/migrations/
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/ ./cmd/...

FROM alpine:3.22
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /out/ /usr/local/bin/
RUN mkdir -p /var/lib/go-web/uploads && chown 10001:10001 /var/lib/go-web/uploads && chmod 700 /var/lib/go-web/uploads
USER 10001:10001
EXPOSE 3100
ENTRYPOINT ["/usr/local/bin/api"]
