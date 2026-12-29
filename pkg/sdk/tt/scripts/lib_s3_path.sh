# shellcheck shell=sh
# Join S3 key segments; empty parts are skipped (destination folder may be the
# only prefix — no mandatory mode subdir like "box/").
s3_join() {
  out=""
  for p in "$@"; do
    [ -n "$p" ] || continue
    # trim leading/trailing slashes
    while [ "${p#/}" != "$p" ]; do p="${p#/}"; done
    while [ "${p%/}" != "$p" ]; do p="${p%/}"; done
    [ -n "$p" ] || continue
    if [ -z "$out" ]; then
      out="$p"
    else
      out="${out}/${p}"
    fi
  done
  echo "$out"
}

# s3_remote BUCKET [seg...] → :s3:bucket/seg/...
s3_remote() {
  echo ":s3:$(s3_join "$@")"
}

# Export rclone/AWS env for S3. Addressing style comes from the S3 Secret when set:
#   path-style:     RCLONE_S3_FORCE_PATH_STYLE=true  (MinIO, many on-prem / Ceph RGW)
#   virtual-hosted: RCLONE_S3_FORCE_PATH_STYLE=false (AWS S3, many cloud providers)
# Also accepts AWS_S3_FORCE_PATH_STYLE / S3_FORCE_PATH_STYLE aliases.
# Unset → path-style (safe default for private endpoints).
s3_export_rclone() {
  export AWS_REGION="${AWS_REGION:-us-east-1}"
  # Prefer AWS_* for --s3-env-auth; fall back to RCLONE_* keys from platform secrets.
  if [ -z "${AWS_ACCESS_KEY_ID:-}" ] && [ -n "${RCLONE_S3_ACCESS_KEY_ID:-}" ]; then
    export AWS_ACCESS_KEY_ID="$RCLONE_S3_ACCESS_KEY_ID"
  fi
  if [ -z "${AWS_SECRET_ACCESS_KEY:-}" ] && [ -n "${RCLONE_S3_SECRET_ACCESS_KEY:-}" ]; then
    export AWS_SECRET_ACCESS_KEY="$RCLONE_S3_SECRET_ACCESS_KEY"
  fi

  export RCLONE_S3_ENDPOINT="${RCLONE_S3_ENDPOINT:-${AWS_ENDPOINT:-}}"
  export RCLONE_S3_REGION="${RCLONE_S3_REGION:-$AWS_REGION}"
  export RCLONE_S3_PROVIDER="${RCLONE_S3_PROVIDER:-Minio}"

  if [ -z "${RCLONE_S3_FORCE_PATH_STYLE+x}" ]; then
    if [ -n "${AWS_S3_FORCE_PATH_STYLE:-}" ]; then
      export RCLONE_S3_FORCE_PATH_STYLE="$AWS_S3_FORCE_PATH_STYLE"
    elif [ -n "${S3_FORCE_PATH_STYLE:-}" ]; then
      export RCLONE_S3_FORCE_PATH_STYLE="$S3_FORCE_PATH_STYLE"
    else
      export RCLONE_S3_FORCE_PATH_STYLE=true
    fi
  fi
  # Re-export so child processes see the chosen value.
  export RCLONE_S3_FORCE_PATH_STYLE
  # Backups never create the bucket: it must exist. rclone would otherwise try
  # CreateBucket on every upload, which fails with a 403 for credentials that may
  # only write objects, and with a 409 on S3 servers that do not answer
  # BucketAlreadyOwnedByYou.
  export RCLONE_S3_NO_CHECK_BUCKET="${RCLONE_S3_NO_CHECK_BUCKET:-true}"
}
