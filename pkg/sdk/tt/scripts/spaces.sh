#!/bin/sh
set -eu
: "${ROUTER_URI:?ROUTER_URI required}"
SPACES_JSON='__SPACES_JSON__'
ATTEMPTS="${ATTEMPTS:-30}"
SLEEP="${SLEEP_SEC:-5}"

for i in $(seq 1 "$ATTEMPTS"); do
  # shellcheck disable=SC2046
  if echo 'return box.info.status' | tt connect $(tt_ssl_args) "tcp://${ROUTER_URI}" -f- 2>/dev/null | grep -qi running; then
    break
  fi
  sleep "$SLEEP"
done

echo "Applying spaces (name/engine): $SPACES_JSON"
# shellcheck disable=SC2046
echo "local json=require('json')
local spaces=json.decode([[${SPACES_JSON}]])
for _,s in ipairs(spaces or {}) do
  local eng = s.engine or 'memtx'
  if not box.space[s.name] then
    box.schema.space.create(s.name, {engine=eng, if_not_exists=true})
  end
end
return true" | tt connect $(tt_ssl_args) "tcp://${ROUTER_URI}" -f-
