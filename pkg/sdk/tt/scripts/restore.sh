#!/bin/sh
set -eu
# Restores one storage member PVC from S3.
# Prefers directory runs layout (destination folder may have empty mode prefix);
# falls back to legacy tar.gz archives.
RESTORE_DIR="/tmp/restore"
S3_BUCKET="${RESTORE_PATH:?RESTORE_PATH required}"
INSTANCE="${INSTANCE:?INSTANCE required}"
NAMESPACE="${NAMESPACE:?NAMESPACE required}"
RESTORE_KIND="${RESTORE_KIND:-auto}"
INCLUDE_WAL="${INCLUDE_WAL:-true}"
RESTORE_SHARD="${RESTORE_SHARD:?RESTORE_SHARD required}"
RESTORE_REPLICA="${RESTORE_REPLICA:?RESTORE_REPLICA required}"
# Optional extra path under destination (usually empty — destination is the folder).
S3_PREFIX="${S3_PREFIX-}"

if ! command -v rclone >/dev/null 2>&1; then
  echo "rclone required in image PATH" >&2
  exit 1
fi

s3_export_rclone

r="$RESTORE_SHARD"
i="$RESTORE_REPLICA"
TARGET="/mnt/storage-${r}-${i}/data"
TARGET_WAL="/mnt/storage-${r}-${i}/wal"

if [ ! -d "$TARGET" ]; then
  echo "missing data mount $TARGET" >&2
  exit 1
fi

mkdir -p "$RESTORE_DIR"

mode_for_kind() {
  case "$1" in
    box) echo box ;;
    hot-memtx|hotMemtx) echo hot-memtx ;;
    replica-cold|replicaCold) echo replica-cold ;;
    *) echo "" ;;
  esac
}

run_id_from_manifest() {
  remote="$1"
  rclone cat "$remote" --s3-env-auth 2>/dev/null | sed -n 's/.*"runId"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' | head -n 1 || true
}

restore_from_run() {
  # $1 = path prefix under bucket (may be empty); $2 = run id
  prefix="$1"
  run_id="$2"
  base=$(s3_remote "$S3_BUCKET" "$prefix" "runs" "$run_id")
  echo "Restoring directory run $(s3_join "$prefix" "runs" "$run_id") → storage-${r}-${i}"
  find "$TARGET" -mindepth 1 -exec rm -rf {} + || true
  if rclone lsf "${base}/storage-${r}-${i}" --s3-env-auth >/dev/null 2>&1; then
    rclone copy "${base}/storage-${r}-${i}" "$TARGET" --s3-env-auth
  else
    echo "No data objects for storage-${r}-${i} in run (ok if RF>1 and only master backed up)"
  fi
  if [ -d "$TARGET_WAL" ]; then
    find "$TARGET_WAL" -mindepth 1 -exec rm -rf {} + || true
    if rclone lsf "${base}/storage-${r}-${i}-wal" --s3-env-auth >/dev/null 2>&1; then
      rclone copy "${base}/storage-${r}-${i}-wal" "$TARGET_WAL" --s3-env-auth
    fi
  fi
}

restore_from_tar() {
  archive_key="$1"
  ARCHIVE_BASE=$(basename "$archive_key")
  ARCHIVE_DATE=$(echo "$ARCHIVE_BASE" | sed -n 's/.*tarantool-backup-\(.*\)-\(full\|box\|hot-memtx\|replica\)\.tar\.gz/\1/p')
  if [ -z "$ARCHIVE_DATE" ]; then
    ARCHIVE_DATE=$(echo "$ARCHIVE_BASE" | sed -n 's/.*tarantool-backup-\(.*\)\.tar\.gz/\1/p')
  fi
  ARCHIVE_PATH="$RESTORE_DIR/$ARCHIVE_BASE"
  echo "Downloading legacy archive $archive_key"
  rclone copy ":s3:$S3_BUCKET/$archive_key" "$RESTORE_DIR" --s3-env-auth
  if [ ! -f "$ARCHIVE_PATH" ]; then
    FOUND=$(find "$RESTORE_DIR" -name "$ARCHIVE_BASE" -type f | head -n 1 || true)
    if [ -n "$FOUND" ]; then
      ARCHIVE_PATH="$FOUND"
    else
      echo "Archive missing after download" >&2
      exit 1
    fi
  fi
  SUBDIR_CNTDB="tarantool-backup-${ARCHIVE_DATE}/storage-${r}-${i}"
  SUBDIR_CHART="tarantool-backup-${ARCHIVE_DATE}/replicaset-${r}-storage-${i}"
  SUBDIR_WAL="tarantool-backup-${ARCHIVE_DATE}/storage-${r}-${i}-wal"
  find "$TARGET" -mindepth 1 -exec rm -rf {} + || true
  if tar -tzf "$ARCHIVE_PATH" | grep -q "${SUBDIR_CNTDB}/"; then
    tar -xzf "$ARCHIVE_PATH" -C "$TARGET" --strip-components=2 "$SUBDIR_CNTDB" || true
  elif tar -tzf "$ARCHIVE_PATH" | grep -q "${SUBDIR_CHART}/"; then
    tar -xzf "$ARCHIVE_PATH" -C "$TARGET" --strip-components=2 "$SUBDIR_CHART" || true
  else
    echo "No archive entry for shard $r replica $i"
  fi
  if [ -d "$TARGET_WAL" ]; then
    find "$TARGET_WAL" -mindepth 1 -exec rm -rf {} + || true
    if tar -tzf "$ARCHIVE_PATH" | grep -q "${SUBDIR_WAL}/"; then
      tar -xzf "$ARCHIVE_PATH" -C "$TARGET_WAL" --strip-components=2 "$SUBDIR_WAL" || true
    fi
  fi
}

pick_latest_tar() {
  pattern="$1"
  rclone lsf ":s3:$S3_BUCKET" --s3-env-auth --files-only -R 2>/dev/null | grep -E "$pattern" | sort | tail -n 1 || true
}

# Resolve run id for a mode. Tries:
#   $S3_PREFIX/latest-$mode.json  (empty prefix → destination root)
#   $S3_PREFIX/$mode/latest.json  (legacy mode subdir)
#   $S3_PREFIX/runs/ listing
#   $mode/runs/ when S3_PREFIX empty
pick_latest_run() {
  mode="$1"
  rid=$(run_id_from_manifest "$(s3_remote "$S3_BUCKET" "$S3_PREFIX" "latest-${mode}.json")")
  if [ -n "$rid" ]; then
    echo "$rid|$S3_PREFIX"
    return 0
  fi
  rid=$(run_id_from_manifest "$(s3_remote "$S3_BUCKET" "$S3_PREFIX" "$mode" "latest.json")")
  if [ -n "$rid" ]; then
    echo "$rid|$(s3_join "$S3_PREFIX" "$mode")"
    return 0
  fi
  rid=$(rclone lsf "$(s3_remote "$S3_BUCKET" "$S3_PREFIX" "runs")" --s3-env-auth --dirs-only 2>/dev/null | sort | tail -n 1 | tr -d '/' || true)
  if [ -n "$rid" ]; then
    echo "$rid|$S3_PREFIX"
    return 0
  fi
  if [ -z "$S3_PREFIX" ]; then
    rid=$(rclone lsf "$(s3_remote "$S3_BUCKET" "$mode" "runs")" --s3-env-auth --dirs-only 2>/dev/null | sort | tail -n 1 | tr -d '/' || true)
    if [ -n "$rid" ]; then
      echo "$rid|$mode"
      return 0
    fi
  fi
  echo ""
}

try_restore_mode() {
  mode="$1"
  picked=$(pick_latest_run "$mode")
  [ -n "$picked" ] || return 1
  run_id="${picked%%|*}"
  pref="${picked#*|}"
  [ -n "$run_id" ] || return 1
  restore_from_run "$pref" "$run_id"
  return 0
}

# Explicit ARCHIVE_NAME wins (legacy key or runs/<id>).
if [ -n "${ARCHIVE_NAME:-}" ]; then
  case "$ARCHIVE_NAME" in
    */runs/*|runs/*)
      run_id=$(echo "$ARCHIVE_NAME" | sed -n 's|.*/runs/\([^/]*\).*|\1|p')
      [ -n "$run_id" ] || run_id=$(echo "$ARCHIVE_NAME" | sed -n 's|^runs/\([^/]*\).*|\1|p')
      pref=$(echo "$ARCHIVE_NAME" | sed -n 's|^\(.*\)/runs/.*|\1|p')
      [ "$pref" = "$ARCHIVE_NAME" ] && pref=""
      [ "$pref" = "runs" ] && pref=""
      restore_from_run "$pref" "$run_id"
      ;;
    *)
      restore_from_tar "$ARCHIVE_NAME"
      ;;
  esac
else
  done=0
  case "$RESTORE_KIND" in
    box|hot-memtx|hotMemtx|replica-cold|replicaCold)
      mode=$(mode_for_kind "$RESTORE_KIND")
      if try_restore_mode "$mode"; then
        done=1
      fi
      ;;
    auto|*)
      for mode in box hot-memtx replica-cold; do
        if try_restore_mode "$mode"; then
          done=1
          break
        fi
      done
      ;;
  esac
  if [ "$done" -eq 0 ]; then
    case "$RESTORE_KIND" in
      box) LAST=$(pick_latest_tar 'box/tarantool-backup-.*-box\.tar\.gz') ;;
      hot-memtx|hotMemtx) LAST=$(pick_latest_tar 'hot-memtx/tarantool-backup-.*-hot-memtx\.tar\.gz') ;;
      replica-cold|replicaCold) LAST=$(pick_latest_tar 'replica-cold/tarantool-backup-.*-replica\.tar\.gz') ;;
      auto|*)
        LAST=$(pick_latest_tar 'box/tarantool-backup-.*-box\.tar\.gz')
        [ -n "$LAST" ] || LAST=$(pick_latest_tar 'hot-memtx/tarantool-backup-.*-hot-memtx\.tar\.gz')
        [ -n "$LAST" ] || LAST=$(pick_latest_tar 'replica-cold/tarantool-backup-.*-replica\.tar\.gz')
        [ -n "$LAST" ] || LAST=$(pick_latest_tar 'tarantool-backup-.*\.(tar\.gz)')
        ;;
    esac
    if [ -z "${LAST:-}" ]; then
      echo "No backups found in s3:$S3_BUCKET (kind=$RESTORE_KIND)" >&2
      exit 1
    fi
    restore_from_tar "$LAST"
  fi
fi

if [ "$INCLUDE_WAL" = "true" ] || [ "$INCLUDE_WAL" = "1" ]; then
  DEST_DIR="$TARGET"
  if [ -d "$TARGET_WAL" ]; then
    DEST_DIR="$TARGET_WAL"
  fi
  REMOTE=$(s3_remote "$S3_BUCKET" "$S3_PREFIX" "wal" "storage-${r}-${i}")
  if rclone lsf "$REMOTE" --s3-env-auth --files-only 2>/dev/null | grep -q '\.xlog$'; then
    echo "Overlay continuous WAL $REMOTE → $DEST_DIR"
    rclone copy "$REMOTE" "$DEST_DIR" --s3-env-auth --include "*.xlog" || true
  fi
fi

ls -lah "$TARGET" || true
echo "Restore complete for storage-${r}-${i}"
