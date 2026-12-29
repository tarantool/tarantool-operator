#!/bin/sh
# Best-effort box.ctl.demote() before SIGTERM (election failover storage pods).
ADMIN_SOCKET="/var/run/tarantool/admin.socket"
TLS="/etc/tarantool/tls"
PORT=3301

if [ -S "$ADMIN_SOCKET" ]; then
  echo 'box.ctl.demote()' | tt connect "$ADMIN_SOCKET" 2>/dev/null && exit 0
fi
PASS="${TT_ADMIN_CRED:-}"
[ -z "$PASS" ] && exit 0
USER="${TT_USER:-admin}"
SSL_ARGS=""
ADDR=""
if [ -f "${TLS}/tls.crt" ] && [ -f "${TLS}/tls.key" ]; then
  if [ -f "${TLS}/ca.crt" ]; then CA="${TLS}/ca.crt"; else CA="${TLS}/tls.crt"; fi
  SSL_ARGS="--sslcafile ${CA} --sslcertfile ${TLS}/tls.crt --sslkeyfile ${TLS}/tls.key"
  if [ -n "${TT_INSTANCE_NAME:-}" ]; then
    INST="${TT_INSTANCE_NAME}"
    SVC="${INST%-*}"
    ADDR="${INST}.${SVC}:${PORT}"
  else
    ADDR="${POD_IP:-127.0.0.1}:${PORT}"
  fi
else
  ADDR="${POD_IP:-127.0.0.1}:${PORT}"
fi
# shellcheck disable=SC2086
echo 'box.ctl.demote()' | tt connect ${SSL_ARGS} "tcp://${USER}:${PASS}@${ADDR}" -f- 2>/dev/null || true
