#!/usr/bin/env bash
# Verify (and optionally document apply) external replication endpoints.
# ENDPOINTS is a space-separated list of host:port (credentials stripped by the operator).
set -euo pipefail

: "${ENDPOINTS:?ENDPOINTS required}"
STRATEGY="${STRATEGY:-applyJob}"
MODE="${MODE:-async}"

echo "ext-replication strategy=${STRATEGY} mode=${MODE}"
fail=0
for raw in ${ENDPOINTS}; do
  ep="${raw##*@}"
  host="${ep%%:*}"
  port="${ep##*:}"
  if [[ -z "${host}" || -z "${port}" || "${host}" == "${port}" ]]; then
    echo "bad endpoint: ${raw}" >&2
    fail=1
    continue
  fi
  echo "probe ${host}:${port}"
  if ! timeout 10 bash -c "echo >/dev/tcp/${host}/${port}" 2>/dev/null; then
    echo "unreachable: ${host}:${port}" >&2
    fail=1
  else
    echo "ok: ${host}:${port}"
  fi
done

if [[ "${fail}" -ne 0 ]]; then
  echo "external replication probe failed" >&2
  exit 1
fi
echo "external replication endpoints reachable (strategy=${STRATEGY})"
exit 0
