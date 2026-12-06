# syntax=docker/dockerfile:1
# Root-only helper: iptables in the gateway network namespace.
# It does not run the gateway and it does not hold secrets.
FROM alpine:3.20
RUN apk add --no-cache iptables
USER root
ENTRYPOINT ["sh"]
