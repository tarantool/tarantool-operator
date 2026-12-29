#!/usr/bin/env bash
# Production backup layout (multi-node safe). Destination folder is the root:
#   s3://$BUCKET[/optional-S3_PREFIX]/runs/$RUN_ID/…
#   s3://$BUCKET[/optional-S3_PREFIX]/latest-$BACKUP_MODE.json
# S3_PREFIX may be empty (common: destination already is the cluster folder).
# Do not default empty prefix to the mode name — that would forbid a bare folder.
#
# Orchestrator never mounts storage PVCs. Member Jobs are also CSI-safe (no PVC):
# box.backup / listing over the network, files via kubectl exec, then rclone to S3.

set -euo pipefail
BACKUP_MODE="${BACKUP_MODE:?BACKUP_MODE required}"
INSTANCE="${INSTANCE:?INSTANCE required}"
NAMESPACE="${NAMESPACE:?NAMESPACE required}"
S3_BUCKET="${BUCKET:?BUCKET required}"
# Allow empty: operator may set S3_PREFIX="" when destination is already a folder.
S3_PREFIX="${S3_PREFIX-}"
REPLICASET_COUNT="${REPLICASET_COUNT:-1}"
REPLICA_COUNT="${REPLICA_COUNT:-1}"
JOBS_IMAGE="${JOBS_IMAGE:?JOBS_IMAGE required}"
JOBS_SA="${JOBS_SA:-tarantool-jobs}"
SCRIPTS_CM="${SCRIPTS_CM:?SCRIPTS_CM required}"
S3_SECRET="${S3_SECRET:?S3_SECRET required}"
CREDENTIALS_SECRET="${CREDENTIALS_SECRET:?CREDENTIALS_SECRET required}"
WAL_ENABLED="${WAL_ENABLED:-false}"
RUN_ID="${RUN_ID:-$(date +%Y%m%d-%H%M%S)}"
TARANTOOL_PORT="${TARANTOOL_PORT:-3301}"
USER="${TT_USER:-client}"
PASS="${TT_PASSWORD:-}"
MEMBER_TIMEOUT="${MEMBER_TIMEOUT:-3600}"

if ! command -v kubectl >/dev/null 2>&1; then
  echo "kubectl required in jobs image" >&2
  exit 1
fi

auth() { if [ -n "$PASS" ]; then echo "${USER}:${PASS}"; else echo "${USER}"; fi; }

s3_export_rclone

DEST_RUN=$(s3_remote "$S3_BUCKET" "$S3_PREFIX" "runs" "$RUN_ID")
LATEST_KEY=$(s3_remote "$S3_BUCKET" "$S3_PREFIX" "latest-${BACKUP_MODE}.json")
PREFIX_DISP="$S3_PREFIX"
[ -n "$PREFIX_DISP" ] || PREFIX_DISP="(empty)"
echo "Backup orchestrate mode=${BACKUP_MODE} run=${RUN_ID} dest=${DEST_RUN} prefix=${PREFIX_DISP}"

MEMBERS=""

pick_master() {
  shard="$1"
  SVC="${INSTANCE}-storage-${shard}"
  for i in $(seq 0 $((REPLICA_COUNT - 1))); do
    NODE="${INSTANCE}-storage-${shard}-${i}.${SVC}.${NAMESPACE}.svc.cluster.local"
    # shellcheck disable=SC2046
    READ_ONLY=$(echo "return box.info.ro" | tt connect $(tt_ssl_args) "tcp://$(auth)@${NODE}:${TARANTOOL_PORT}" -f- 2>/dev/null || true)
    if echo "$READ_ONLY" | grep -q false; then
      echo "$i"
      return 0
    fi
  done
  return 1
}

pick_replica() {
  shard="$1"
  SVC="${INSTANCE}-storage-${shard}"
  for i in $(seq 0 $((REPLICA_COUNT - 1))); do
    NODE="${INSTANCE}-storage-${shard}-${i}.${SVC}.${NAMESPACE}.svc.cluster.local"
    # shellcheck disable=SC2046
    READ_ONLY=$(echo "return box.info.ro" | tt connect $(tt_ssl_args) "tcp://$(auth)@${NODE}:${TARANTOOL_PORT}" -f- 2>/dev/null || true)
    if echo "$READ_ONLY" | grep -q true; then
      echo "$i"
      return 0
    fi
  done
  return 1
}

job_name() {
  shard="$1"
  replica="$2"
  # Job names must be <= 63 chars.
  raw="${INSTANCE}-bm-${BACKUP_MODE}-${RUN_ID}-${shard}-${replica}"
  echo "$raw" | awk '{print substr($0,1,63)}'
}

create_member_job() {
  shard="$1"
  replica="$2"
  name=$(job_name "$shard" "$replica")

  vol_yaml=$(cat <<EOF
        - name: scripts
          configMap:
            name: ${SCRIPTS_CM}
            defaultMode: 365
EOF
)
  mount_yaml=$(cat <<EOF
            - name: scripts
              mountPath: /scripts
              readOnly: true
EOF
)
  # TT_SSL_* paths are useless without the Secret mount (TLS backup hangs on connect).
  if [ -n "${TT_SSL_CA:-}" ]; then
    tls_mount=$(dirname "$TT_SSL_CA")
    tls_secret="${TLS_SECRET:-}"
    if [ -z "$tls_secret" ]; then
      tls_secret="${INSTANCE}-tls-certificate"
    fi
    vol_yaml="${vol_yaml}
        - name: tarantool-tls
          secret:
            secretName: ${tls_secret}"
    mount_yaml="${mount_yaml}
            - name: tarantool-tls
              mountPath: ${tls_mount}
              readOnly: true"
  fi

  echo "Creating member Job ${name} for storage-${shard}-${replica}"
  kubectl -n "$NAMESPACE" delete job "$name" --ignore-not-found >/dev/null 2>&1 || true
  sched_block=""
  if [ -n "${MEMBER_SCHED_YAML:-}" ]; then
    sched_block="${MEMBER_SCHED_YAML}
"
  fi
  cat <<EOF | kubectl -n "$NAMESPACE" apply -f -
apiVersion: batch/v1
kind: Job
metadata:
  name: ${name}
  labels:
    app.kubernetes.io/name: tarantool
    app.kubernetes.io/instance: ${INSTANCE}
    tarantool.example.org/job: backup-member
    tarantool.example.org/backup-mode: ${BACKUP_MODE}
    tarantool.example.org/backup-run: "${RUN_ID}"
    tarantool.example.org/shard: "${shard}"
    tarantool.example.org/replica: "${replica}"
spec:
  backoffLimit: 1
  ttlSecondsAfterFinished: 600
  template:
    metadata:
      labels:
        app.kubernetes.io/name: tarantool
        app.kubernetes.io/instance: ${INSTANCE}
        tarantool.example.org/job: backup-member
    spec:
      restartPolicy: OnFailure
      serviceAccountName: ${JOBS_SA}
${sched_block}      volumes:
${vol_yaml}
      containers:
        - name: backup
          image: ${JOBS_IMAGE}
          imagePullPolicy: IfNotPresent
          command: ["/bin/bash", "/scripts/backup-member.sh"]
          envFrom:
            - secretRef:
                name: ${S3_SECRET}
          env:
            - name: BACKUP_MODE
              value: ${BACKUP_MODE}
            - name: BACKUP_SHARD
              value: "${shard}"
            - name: BACKUP_REPLICA
              value: "${replica}"
            - name: BACKUP_POD
              value: "${BACKUP_POD:-}"
            - name: BACKUP_HEADLESS
              value: "${BACKUP_HEADLESS:-}"
            - name: RUN_ID
              value: ${RUN_ID}
            - name: INSTANCE
              value: ${INSTANCE}
            - name: NAMESPACE
              value: ${NAMESPACE}
            - name: BUCKET
              value: ${S3_BUCKET}
            - name: S3_PREFIX
              value: ${S3_PREFIX}
            - name: TARANTOOL_PORT
              value: "${TARANTOOL_PORT}"
            - name: TT_USER
              valueFrom:
                secretKeyRef:
                  name: ${CREDENTIALS_SECRET}
                  key: username
            - name: TT_PASSWORD
              valueFrom:
                secretKeyRef:
                  name: ${CREDENTIALS_SECRET}
                  key: password
            - name: TT_SSL_CA
              value: "${TT_SSL_CA:-}"
            - name: TT_SSL_CERT
              value: "${TT_SSL_CERT:-}"
            - name: TT_SSL_KEY
              value: "${TT_SSL_KEY:-}"
          volumeMounts:
${mount_yaml}
EOF
  MEMBERS="${MEMBERS} ${shard}-${replica}"
  echo "$name" >> /tmp/member-jobs
}

: > /tmp/member-jobs

case "$BACKUP_MODE" in
  box|hot-memtx)
    if [ -n "${BACKUP_TARGETS:-}" ]; then
      IFS=';'
      for item in $BACKUP_TARGETS; do
        [ -n "$item" ] || continue
        pod="${item%%:*}"
        rest="${item#${pod}:}"
        headless="${rest%%:*}"
        rest="${rest#${headless}:}"
        shard="${rest%%:*}"
        replica="${rest#${shard}:}"
        export BACKUP_POD="$pod"
        export BACKUP_HEADLESS="$headless"
        create_member_job "$shard" "$replica"
      done
    else
      for r in $(seq 0 $((REPLICASET_COUNT - 1))); do
        idx=$(pick_master "$r") || {
          echo "No master in shard $r" >&2
          exit 1
        }
        create_member_job "$r" "$idx"
      done
    fi
    ;;
  replica-cold)
    if [ "$REPLICA_COUNT" -lt 2 ]; then
      echo "replica-cold requires replicaCount >= 2" >&2
      exit 1
    fi
    if [ -n "${BACKUP_TARGETS:-}" ]; then
      IFS=';'
      for item in $BACKUP_TARGETS; do
        [ -n "$item" ] || continue
        pod="${item%%:*}"
        rest="${item#${pod}:}"
        headless="${rest%%:*}"
        rest="${rest#${headless}:}"
        shard="${rest%%:*}"
        replica="${rest#${shard}:}"
        export BACKUP_POD="$pod"
        export BACKUP_HEADLESS="$headless"
        create_member_job "$shard" "$replica"
      done
    else
      for r in $(seq 0 $((REPLICASET_COUNT - 1))); do
        idx=$(pick_replica "$r") || {
          echo "No RO replica in shard $r" >&2
          exit 1
        }
        create_member_job "$r" "$idx"
      done
    fi
    ;;
  wal)
    if [ -n "${BACKUP_TARGETS:-}" ]; then
      IFS=';'
      for item in $BACKUP_TARGETS; do
        [ -n "$item" ] || continue
        pod="${item%%:*}"
        rest="${item#${pod}:}"
        headless="${rest%%:*}"
        rest="${rest#${headless}:}"
        shard="${rest%%:*}"
        replica="${rest#${shard}:}"
        export BACKUP_POD="$pod"
        export BACKUP_HEADLESS="$headless"
        create_member_job "$shard" "$replica"
      done
    else
      for r in $(seq 0 $((REPLICASET_COUNT - 1))); do
        for i in $(seq 0 $((REPLICA_COUNT - 1))); do
          create_member_job "$r" "$i"
        done
      done
    fi
    ;;
  *)
    echo "Unknown BACKUP_MODE=$BACKUP_MODE" >&2
    exit 1
    ;;
esac

failed=0
while IFS= read -r jn; do
  [ -n "$jn" ] || continue
  echo "Waiting for Job $jn"
  if ! kubectl -n "$NAMESPACE" wait --for=condition=complete "job/$jn" --timeout="${MEMBER_TIMEOUT}s"; then
    echo "Job $jn did not complete" >&2
    kubectl -n "$NAMESPACE" describe "job/$jn" | tail -n 40 || true
    failed=1
  fi
done < /tmp/member-jobs

if [ "$failed" -ne 0 ]; then
  exit 1
fi

# Manifest only (no re-download / re-pack of member data).
MANIFEST="/tmp/manifest-${RUN_ID}.json"
members_json=$(echo "$MEMBERS" | awk 'BEGIN{printf "["} {for(i=1;i<=NF;i++){if(i>1)printf ","; printf "\"%s\"",$i}} END{printf "]"}')
printf '{"mode":"%s","runId":"%s","prefix":"%s","members":%s}\n' \
  "$BACKUP_MODE" "$RUN_ID" "$S3_PREFIX" "$members_json" > "$MANIFEST"
rclone copyto "$MANIFEST" "${DEST_RUN}/manifest.json" --s3-env-auth
rclone copyto "$MANIFEST" "$LATEST_KEY" --s3-env-auth
# Compat: also publish under mode subdir when prefix empty (older docs used box/latest.json).
if [ -z "$S3_PREFIX" ]; then
  rclone copyto "$MANIFEST" "$(s3_remote "$S3_BUCKET" "$BACKUP_MODE" "latest.json")" --s3-env-auth || true
fi
echo "Backup run ${RUN_ID} complete; members:${MEMBERS}"
