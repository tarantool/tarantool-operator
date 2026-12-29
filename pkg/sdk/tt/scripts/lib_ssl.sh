# shellcheck shell=sh
tt_ssl_args() {
  if [ -n "${TT_SSL_CA:-}" ] && [ -f "${TT_SSL_CA}" ]; then
    set -- --sslcafile "${TT_SSL_CA}"
    [ -n "${TT_SSL_CERT:-}" ] && [ -f "${TT_SSL_CERT}" ] && set -- "$@" --sslcertfile "${TT_SSL_CERT}"
    [ -n "${TT_SSL_KEY:-}" ] && [ -f "${TT_SSL_KEY}" ] && set -- "$@" --sslkeyfile "${TT_SSL_KEY}"
    echo "$@"
  fi
}
