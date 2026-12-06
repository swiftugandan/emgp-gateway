# syntax=docker/dockerfile:1
# Conformance suite binary used by fixture, authority and print-client-config.
# The tree under third_party/emgp-conformance is copied, not modified.
FROM golang:1.22-alpine AS build
WORKDIR /src
COPY third_party/emgp-conformance/ ./
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/emgp-conformance ./cmd/emgp-conformance

FROM alpine:3.20
RUN apk add --no-cache ca-certificates wget \
    && addgroup -g 65532 nonroot \
    && adduser -D -H -u 65532 -G nonroot nonroot
COPY --from=build /out/emgp-conformance /usr/local/bin/emgp-conformance
COPY deploy/suite-entrypoint.sh /usr/local/bin/suite-entrypoint
COPY deploy/load-runtime-env.sh /usr/local/lib/load-runtime-env.sh
COPY deploy/print-client-config.sh /usr/local/bin/print-client-config
RUN chmod 755 /usr/local/bin/suite-entrypoint /usr/local/bin/print-client-config /usr/local/bin/emgp-conformance \
    && chmod 644 /usr/local/lib/load-runtime-env.sh
USER nonroot:nonroot
ENTRYPOINT ["/usr/local/bin/suite-entrypoint"]
