# syntax=docker/dockerfile:1
FROM golang:1.22-alpine AS build
WORKDIR /src
COPY go.mod ./
COPY cmd ./cmd
COPY internal ./internal
COPY docs ./docs
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /emgp-gateway ./cmd/emgp-gateway

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /emgp-gateway /emgp-gateway
USER nonroot:nonroot
ENTRYPOINT ["/emgp-gateway"]
CMD ["--help"]
