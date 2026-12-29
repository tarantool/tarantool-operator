#!/bin/sh
# After S3 restore: snapshot keeps donor password hashes while pods get new
# TT_*_CRED from cluster Secrets. Force-apply Secret passwords via local console
# (works even when iproto auth still mismatches). Also break RF>=2 election /
# synchro deadlock when the donor synchro owner UUID is absent.
#
# Env (from Job):
#   CLIENT_USER          — Spec client username (default client)
#   EXTRA_USER_BINDINGS  — "user=ENV user2=ENV2 …" for Spec.credentials.users
set -eu
INSTANCE="${INSTANCE:?INSTANCE required}"
NAMESPACE="${NAMESPACE:?NAMESPACE required}"
TT_CONTAINER="${TT_CONTAINER:-tarantool}"
CLIENT_USER="${CLIENT_USER:-client}"
EXTRA_USER_BINDINGS="${EXTRA_USER_BINDINGS-}"
POD="${STORAGE_POD:?STORAGE_POD required}"
TT_BIN="${TT_BIN:-tt}"
# The instance console socket sits under the working directory of the image,
# /opt/tarantool in the official Tarantool image: var/run/<instance>/tarantool.control.
RUN_DIR="${TARANTOOL_RUN_DIR:-/opt/tarantool/var/run}"
SOCK="${RUN_DIR}/${POD}/tarantool.control"

if ! command -v kubectl >/dev/null 2>&1; then
  echo "kubectl required in jobs image" >&2
  exit 1
fi

echo "waiting for ${POD} console socket"
i=0
while [ "$i" -lt 60 ]; do
  if kubectl -n "$NAMESPACE" get pod "$POD" >/dev/null 2>&1 \
    && kubectl -n "$NAMESPACE" exec "$POD" -c "$TT_CONTAINER" -- test -S "$SOCK" 2>/dev/null; then
    break
  fi
  i=$((i + 1))
  sleep 5
done
if ! kubectl -n "$NAMESPACE" exec "$POD" -c "$TT_CONTAINER" -- test -S "$SOCK" 2>/dev/null; then
  echo "timeout waiting for ${POD} control socket" >&2
  exit 1
fi

# Build Lua on the Job side so every Spec user is included (not hardcoded).
LUA_FILE=$(mktemp)
trap 'rm -f "$LUA_FILE"' EXIT
{
  cat <<'LUA'
local steps = {}
local function step(name, fn)
  local ok, err = pcall(fn)
  steps[#steps + 1] = { name, ok, ok or tostring(err) }
end
step('synchro_q1', function() box.cfg{replication_synchro_quorum = 1} end)
step('election_candidate', function() box.cfg{election_mode = 'candidate'} end)
step('promote', function()
  if box.info.ro then
    box.ctl.promote()
  end
end)
step('passwd_admin', function()
  box.schema.user.passwd('admin', os.getenv('TT_ADMIN_CRED'))
end)
LUA
  # client user from Spec (may not be "client")
  cu=$(printf '%s' "$CLIENT_USER" | sed "s/'/\\\\'/g")
  cat <<LUA
step('passwd_client', function()
  local p = os.getenv('TT_CLIENT_CRED')
  if p and p ~= '' then
    box.schema.user.passwd('${cu}', p)
  end
end)
LUA
  # Spec.credentials.users → TT_EXTRA_USER_*_CRED already on the storage pod
  for binding in $EXTRA_USER_BINDINGS; do
    user=${binding%%=*}
    envn=${binding#*=}
    [ -n "$user" ] && [ -n "$envn" ] && [ "$user" != "$binding" ] || continue
    u_esc=$(printf '%s' "$user" | sed "s/'/\\\\'/g")
    e_esc=$(printf '%s' "$envn" | sed "s/'/\\\\'/g")
    cat <<LUA
step('passwd_${u_esc}', function()
  local p = os.getenv('${e_esc}')
  if p and p ~= '' then
    pcall(box.schema.user.passwd, '${u_esc}', p)
  end
end)
LUA
  done
  cat <<'LUA'
return steps, { ro = box.info.ro, election = box.info.election }
LUA
} > "$LUA_FILE"

echo "applying cluster Secret passwords on ${POD} (console); client=${CLIENT_USER}; extras=${EXTRA_USER_BINDINGS:-none}"
kubectl -n "$NAMESPACE" exec -i "$POD" -c "$TT_CONTAINER" -- sh -c "
set -eu
SOCK='$SOCK'
test -n \"\$TT_ADMIN_CRED\" || { echo 'TT_ADMIN_CRED empty in storage pod' >&2; exit 2; }
cat > /tmp/restore-creds.lua
${TT_BIN} connect \"unix:///\${SOCK}\" -f /tmp/restore-creds.lua
" < "$LUA_FILE"

echo "restore credentials applied"
