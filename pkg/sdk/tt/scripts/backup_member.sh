#!/usr/bin/env bash
# Member backup: CSI-safe — does not mount storage PVCs.
# box.backup / file discovery over the network; copy listed files via kubectl exec
# into the storage Pod that already holds the RWO volume (lvm-localpv cannot co-mount).
set -euo pipefail
BACKUP_MODE="${BACKUP_MODE:?BACKUP_MODE required}"
BACKUP_SHARD="${BACKUP_SHARD:?BACKUP_SHARD required}"
BACKUP_REPLICA="${BACKUP_REPLICA:?BACKUP_REPLICA required}"
RUN_ID="${RUN_ID:?RUN_ID required}"
INSTANCE="${INSTANCE:?INSTANCE required}"
NAMESPACE="${NAMESPACE:?NAMESPACE required}"
S3_BUCKET="${BUCKET:?BUCKET required}"
# Allow empty prefix (destination folder is the backup root).
S3_PREFIX="${S3_PREFIX-}"
TARANTOOL_PORT="${TARANTOOL_PORT:-3301}"
USER="${TT_USER:-client}"
PASS="${TT_PASSWORD:-}"
TT_CONTAINER="${TT_CONTAINER:-tarantool}"

r="$BACKUP_SHARD"
i="$BACKUP_REPLICA"
POD="${INSTANCE}-storage-${r}-${i}"
SVC="${INSTANCE}-storage-${r}"
if [ -n "${BACKUP_POD:-}" ]; then
  POD="$BACKUP_POD"
  SVC="${BACKUP_HEADLESS:-$SVC}"
fi
NODE="${POD}.${SVC}.${NAMESPACE}.svc.cluster.local"

if ! command -v kubectl >/dev/null 2>&1; then
  echo "kubectl required in jobs image" >&2
  exit 1
fi

auth() { if [ -n "$PASS" ]; then echo "${USER}:${PASS}"; else echo "${USER}"; fi; }

# redact hides the password of a tcp://user:pass@host URI in tool output.
redact() { sed 's#//[^@/ ]*@#//***@#g'; }

# box.backup stays active on the instance until it is stopped, and a second
# backup then fails with "already in progress". Stop it on every way out.
BACKUP_STARTED=0
stop_backup() {
  [ "$BACKUP_STARTED" = 1 ] || return 0
  # shellcheck disable=SC2046
  echo "return box.backup.stop()" | tt connect $(tt_ssl_args) "tcp://$(auth)@${NODE}:${TARANTOOL_PORT}" -f- >/dev/null 2>&1 || true
}
trap stop_backup EXIT

s3_export_rclone

REMOTE_BASE=$(s3_remote "$S3_BUCKET" "$S3_PREFIX" "runs" "$RUN_ID")
REMOTE_DATA="${REMOTE_BASE}/storage-${r}-${i}"
REMOTE_WAL="${REMOTE_BASE}/storage-${r}-${i}-wal"

upload_path() {
  src="$1"
  dest_remote="$2"
  if [ ! -f "$src" ] && [ ! -d "$src" ]; then
    echo "missing $src" >&2
    return 1
  fi
  echo "rclone copy $src -> $dest_remote"
  rclone copy "$src" "$dest_remote" --s3-env-auth
}

# Stream one file from the storage Pod filesystem (paths from box.backup or listing).
copy_from_pod() {
  file="$1"
  dest="$2"
  case "$file" in
    /data/*)
      rel="${file#/data/}"
      src_in_pod="/data/${rel}"
      ;;
    /wal/*)
      rel="${file#/wal/}"
      src_in_pod="/wal/${rel}"
      ;;
    *)
      echo "Unsupported backup path: $file" >&2
      return 1
      ;;
  esac
  mkdir -p "$(dirname "$dest")"
  echo " - ${POD}:${src_in_pod} -> $dest"
  if ! kubectl -n "$NAMESPACE" exec "$POD" -c "$TT_CONTAINER" -- test -f "$src_in_pod" 2>/dev/null; then
    # Single-volume layouts keep xlogs under /data.
    if [ "${file#/wal/}" != "$file" ]; then
      src_in_pod="/data/${rel}"
      if ! kubectl -n "$NAMESPACE" exec "$POD" -c "$TT_CONTAINER" -- test -f "$src_in_pod" 2>/dev/null; then
        echo "File not found in pod: $file" >&2
        return 1
      fi
    else
      echo "File not found in pod: $src_in_pod" >&2
      return 1
    fi
  fi
  kubectl -n "$NAMESPACE" exec "$POD" -c "$TT_CONTAINER" -- cat "$src_in_pod" > "$dest"
}

pod_ls() {
  # List files in the storage Pod; empty on missing globs.
  kubectl -n "$NAMESPACE" exec "$POD" -c "$TT_CONTAINER" -- sh -c "$1" 2>/dev/null || true
}

case "$BACKUP_MODE" in
  box|replica-cold)
    echo "box.backup.start on $NODE (mode=$BACKUP_MODE)"
    # shellcheck disable=SC2046
    BACKUP_STARTED=1
    BACKUP_ERR=$(mktemp)
    BACKUP_OUTPUT=$(echo "return box.backup.start()" | tt connect $(tt_ssl_args) "tcp://$(auth)@${NODE}:${TARANTOOL_PORT}" -f- 2>"$BACKUP_ERR" || true)
    FILES=$(echo "$BACKUP_OUTPUT" | grep -oE '/(data|wal)/[^ ]+' || true)
    if [ -z "$FILES" ]; then
      echo "No backup files from box.backup.start()" >&2
      echo "tt connect output: $(echo "$BACKUP_OUTPUT" | redact)" >&2
      echo "tt connect error: $(redact < "$BACKUP_ERR")" >&2
      exit 1
    fi
    STAGE="/tmp/member-${r}-${i}"
    rm -rf "$STAGE"
    mkdir -p "$STAGE/data" "$STAGE/wal"
    for file in $FILES; do
      case "$file" in
        /data/*)
          rel="${file#/data/}"
          dest="${STAGE}/data/${rel}"
          ;;
        /wal/*)
          rel="${file#/wal/}"
          dest="${STAGE}/wal/${rel}"
          ;;
        *)
          echo "Unsupported path $file" >&2
          exit 1
          ;;
      esac
      copy_from_pod "$file" "$dest" || exit 1
    done
    stop_backup
    BACKUP_STARTED=0
    if [ -n "$(ls -A "$STAGE/data" 2>/dev/null || true)" ]; then
      upload_path "$STAGE/data" "$REMOTE_DATA"
    fi
    if [ -n "$(ls -A "$STAGE/wal" 2>/dev/null || true)" ]; then
      upload_path "$STAGE/wal" "$REMOTE_WAL"
    fi
    rm -rf "$STAGE"
    ;;
  hot-memtx)
    STAGE="/tmp/member-${r}-${i}"
    rm -rf "$STAGE"
    mkdir -p "$STAGE/data" "$STAGE/wal"
    SNAP_LIST=$(pod_ls 'ls -1 /data/*.snap 2>/dev/null')
    if [ -z "$SNAP_LIST" ]; then
      echo "No .snap in $POD:/data" >&2
      exit 1
    fi
    SNAP_BASE=$(echo "$SNAP_LIST" | sed 's|.*/||' | sort | tail -n 1)
    copy_from_pod "/data/${SNAP_BASE}" "$STAGE/data/$SNAP_BASE" || exit 1
    SNAP_LSN=$(echo "$SNAP_BASE" | sed -n 's/^\([0-9][0-9]*\)\.snap$/\1/p')
    XLOG_LIST=$(pod_ls 'ls -1 /wal/*.xlog 2>/dev/null')
    if [ -z "$XLOG_LIST" ]; then
      XLOG_LIST=$(pod_ls 'ls -1 /data/*.xlog 2>/dev/null')
    fi
    if [ -n "$XLOG_LIST" ]; then
      for xlog_path in $(echo "$XLOG_LIST" | sort); do
        base=$(basename "$xlog_path")
        xln=$(echo "$base" | sed -n 's/^\([0-9][0-9]*\)\.xlog$/\1/p')
        if [ -n "$SNAP_LSN" ] && [ -n "$xln" ] && [ "$xln" -lt "$SNAP_LSN" ] 2>/dev/null; then
          continue
        fi
        # Prefer /wal path when listing came from /wal; else /data.
        case "$xlog_path" in
          /wal/*) copy_from_pod "/wal/${base}" "$STAGE/wal/$base" || exit 1 ;;
          *) copy_from_pod "/data/${base}" "$STAGE/wal/$base" || exit 1 ;;
        esac
      done
    fi
    upload_path "$STAGE/data" "$REMOTE_DATA"
    if [ -n "$(ls -A "$STAGE/wal" 2>/dev/null || true)" ]; then
      upload_path "$STAGE/wal" "$REMOTE_WAL"
    fi
    rm -rf "$STAGE"
    ;;
  wal)
    STAGE="/tmp/wal-${r}-${i}"
    rm -rf "$STAGE"
    mkdir -p "$STAGE"
    XLOG_LIST=$(pod_ls 'ls -1 /wal/*.xlog 2>/dev/null')
    prefix="/wal"
    if [ -z "$XLOG_LIST" ]; then
      XLOG_LIST=$(pod_ls 'ls -1 /data/*.xlog 2>/dev/null')
      prefix="/data"
    fi
    if [ -z "$XLOG_LIST" ]; then
      echo "No *.xlog for storage-${r}-${i} (ok if empty)"
      exit 0
    fi
    for xlog_path in $XLOG_LIST; do
      base=$(basename "$xlog_path")
      copy_from_pod "${prefix}/${base}" "$STAGE/$base" || exit 1
    done
    if [ -z "$(ls -A "$STAGE" 2>/dev/null || true)" ]; then
      exit 0
    fi
    # Continuous WAL: under destination [/prefix]/wal/storage-s-r (prefix may be empty).
    rclone sync "$STAGE" "$(s3_remote "$S3_BUCKET" "$S3_PREFIX" "wal" "storage-${r}-${i}")" --s3-env-auth
    rm -rf "$STAGE"
    ;;
  *)
    echo "Unknown BACKUP_MODE=$BACKUP_MODE" >&2
    exit 1
    ;;
esac

echo "Member backup done storage-${r}-${i} mode=${BACKUP_MODE}"
