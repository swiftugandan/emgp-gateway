#!/bin/sh
# Generate runtime secrets and stage a static busybox for the distroless
# gateway. Idempotent: a second start does not rotate an existing env file.
set -eu
dest=/var/emgp
mkdir -p "$dest"
umask 077

rand_hex() {
  # 16 bytes -> 32 hex chars. Matches `openssl rand -hex 16` in scripts/dev.sh.
  od -An -N16 -tx1 /dev/urandom | tr -d ' \t\n'
}

if [ ! -s "$dest/emgp.env" ]; then
  token=$(rand_hex)
  as_secret=$(rand_hex)
  idp_secret=$(rand_hex)
  # Same shape as `emgp-gateway keys gen`: kid, colon, standard base64.
  cursor=$(dd if=/dev/urandom bs=32 count=1 2>/dev/null | base64 | tr -d '\n')
  {
    printf 'EMGP_UPSTREAM_TOKEN=%s\n' "$token"
    printf 'EMGP_CURSOR_KEYS=k1:%s\n' "$cursor"
    printf 'EMGP_AUTH_CLIENT_SECRET=%s\n' "$as_secret"
    printf 'EMGP_AUTH_IDP_CLIENT_SECRET=%s\n' "$idp_secret"
  } > "$dest/emgp.env"
  chmod 440 "$dest/emgp.env"
  chown 65532:65532 "$dest/emgp.env"
fi

if [ ! -x "$dest/busybox" ]; then
  cp /bin/busybox "$dest/busybox"
  chown 65532:65532 "$dest/busybox"
  chmod 755 "$dest/busybox"
fi
