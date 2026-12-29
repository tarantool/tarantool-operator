#!/usr/bin/env bash
# End-to-end run against a real cluster (k3s, or any cluster that can see the
# images). It installs the operator and a one router, one storage cluster,
# then checks the things unit tests cannot: the cluster becomes Ready, vshard
# is bootstrapped, a spec change rolls the pod, and the pause annotation holds
# a change back.
#
#   E2E_CONTEXT=default make e2e-k3s
#
# The script never touches a namespace that is not its own, but the CRDs are
# cluster-wide. It removes the CRDs only when it installed them.
#
# Image sources:
#   E2E_IMAGES=build    make images with $CONTAINER_TOOL (needs network). Default.
#   E2E_IMAGES=offline  build from local binaries and the vshard and metrics
#                       sources in VSHARD_SRC and METRICS_SRC.
#   E2E_IMAGES=none     use images already present in the cluster.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
: "${E2E_CONTEXT:?set E2E_CONTEXT to the kube context to use, for example E2E_CONTEXT=default}"
E2E_IMAGES="${E2E_IMAGES:-build}"
CONTAINER_TOOL="${CONTAINER_TOOL:-podman}"
IMAGE_TAG="${IMAGE_TAG:-e2e}"
IMAGE_REPO="${IMAGE_REPO:-localhost}"
IMPORT_CMD="${IMPORT_CMD:-sudo -n k3s ctr images import -}"
STORAGE_CLASS="${STORAGE_CLASS:-local-path}"
SYS_NS="${SYS_NS:-tarantool-e2e-system}"
APP_NS="${APP_NS:-tarantool-e2e}"
KEEP="${KEEP:-0}"
TLS_NS="${TLS_NS:-tarantool-e2e-tls}"
CRUD_NS="${CRUD_NS:-tarantool-e2e-crud}"
BACKUP_NS="${BACKUP_NS:-tarantool-e2e-backup}"
ROLL_NS="${ROLL_NS:-tarantool-e2e-roll}"
SCENARIOS="${SCENARIOS:-fresh_cluster resources_roll pause tls crud backup multi_replica_roll}"
TIMEOUT="${TIMEOUT:-240s}"
ALPINE_IMAGE="${ALPINE_IMAGE:-docker.io/library/alpine:3.21.3}"
TARANTOOL_IMAGE="${TARANTOOL_IMAGE:-docker.io/tarantool/tarantool:3.9}"

K=(kubectl --context "$E2E_CONTEXT")
H=(helm --kube-context "$E2E_CONTEXT")
WORK="$(mktemp -d)"
CRDS_INSTALLED=0

log() { printf '\n==> %s\n' "$*"; }
fail() { printf 'FAIL: %s\n' "$*" >&2; dump; exit 1; }

dump() {
  "${K[@]}" -n "$APP_NS" get pods,pvc,tarantoolclusters,ttclusters,ttreplicasets 2>&1 | head -30 || true
  "${K[@]}" -n "$APP_NS" get ttcluster demo -o jsonpath='{range .status.conditions[*]}{.type}={.status} {.reason}: {.message}{"\n"}{end}' 2>&1 | cut -c1-300 || true
  "${K[@]}" -n "$SYS_NS" logs deploy/tarantool-operator-lifecycle --tail=30 2>&1 | cut -c1-300 || true
}

cleanup() {
  local rc=$?
  if [[ "$KEEP" == "1" ]]; then
    log "KEEP=1: leaving namespaces $APP_NS and $SYS_NS"
  else
    log "cleanup"
    "${H[@]}" -n "$APP_NS" uninstall demo >/dev/null 2>&1 || true
    "${H[@]}" -n "$TLS_NS" uninstall demo >/dev/null 2>&1 || true
    "${H[@]}" -n "$CRUD_NS" uninstall demo >/dev/null 2>&1 || true
    "${H[@]}" -n "$BACKUP_NS" uninstall demo >/dev/null 2>&1 || true
    "${H[@]}" -n "$ROLL_NS" uninstall demo >/dev/null 2>&1 || true
    "${K[@]}" -n "$BACKUP_NS" delete pvc --all --wait=false >/dev/null 2>&1 || true
    # The operator removes its finalizers while the cluster objects go away. Wait for
    # that before it is uninstalled, or a namespace stays Terminating forever.
    for ns in "$APP_NS" "$TLS_NS" "$CRUD_NS" "$BACKUP_NS" "$ROLL_NS"; do
      "${K[@]}" -n "$ns" wait --for=delete tarantoolcluster --all --timeout=120s >/dev/null 2>&1 || true
    done
    "${K[@]}" -n "$CRUD_NS" delete pvc --all --wait=false >/dev/null 2>&1 || true
    "${K[@]}" -n "$TLS_NS" delete pvc --all --wait=false >/dev/null 2>&1 || true
    "${K[@]}" -n "$APP_NS" delete pvc --all --wait=false >/dev/null 2>&1 || true
    "${K[@]}" -n "$ROLL_NS" delete pvc --all --wait=false >/dev/null 2>&1 || true
    "${H[@]}" -n "$SYS_NS" uninstall tt-e2e >/dev/null 2>&1 || true
    "${K[@]}" delete ns "$APP_NS" "$TLS_NS" "$CRUD_NS" "$BACKUP_NS" "$ROLL_NS" "$SYS_NS" --wait=true --timeout=180s >/dev/null 2>&1 || true
    if [[ "$CRDS_INSTALLED" == "1" ]]; then
      "${K[@]}" delete -f "$ROOT/charts/tarantool-operator/files/crds/" >/dev/null 2>&1 || true
    fi
  fi
  rm -rf "$WORK"
  exit "$rc"
}
trap cleanup EXIT

wait_for() { # description, command...
  local what="$1"; shift
  local deadline=$((SECONDS + ${WAIT_SECONDS:-240}))
  until "$@" >/dev/null 2>&1; do
    ((SECONDS < deadline)) || fail "timed out waiting for: $what"
    sleep 3
  done
}

ready_in() { [[ "$("${K[@]}" -n "$1" get ttcluster demo -o jsonpath='{.status.ready}')" == "true" ]]; }
cluster_ready() { ready_in "$APP_NS"; }
bootstrapped() { [[ "$("${K[@]}" -n "$APP_NS" get ttcluster demo -o jsonpath='{.status.conditions[?(@.type=="Progressing")].status}')" != "True" ]]; }
pod_uid() { "${K[@]}" -n "$APP_NS" get pod "$1" -o jsonpath='{.metadata.uid}'; }
pod_ready_in() { [[ "$("${K[@]}" -n "$1" get pod "$2" -o jsonpath='{.status.containerStatuses[?(@.name=="tarantool")].ready}')" == "true" ]]; }
pod_ready() { [[ "$("${K[@]}" -n "$APP_NS" get pod "$1" -o jsonpath='{.status.containerStatuses[?(@.name=="tarantool")].ready}')" == "true" ]]; }

buckets_known() { router_eval 'return vshard.router.info().bucket' | grep -q '"unknown":0'; }

router_eval() { # lua expression returning a value
  "${K[@]}" -n "$APP_NS" exec routers-001-0 -c tarantool -- sh -c "tarantool -e '
local nb = require(\"net.box\")
local c = nb.connect(\"routers-001-0.routers-001:3301\", {user = \"admin\", password = os.getenv(\"TT_ADMIN_CRED\")})
print(require(\"json\").encode(c:eval(\"$1\")))
os.exit()'" 2>&1
}

build_images() {
  case "$E2E_IMAGES" in
    none) return ;;
    build)
      log "build images with $CONTAINER_TOOL"
      make -C "$ROOT" images CONTAINER_TOOL="$CONTAINER_TOOL" IMAGE_REGISTRY="$IMAGE_REPO/" IMAGE_TAG="$IMAGE_TAG"
      ;;
    offline)
      : "${VSHARD_SRC:?set VSHARD_SRC to a vshard checkout (the vshard directory inside it is used)}"
      : "${METRICS_SRC:?set METRICS_SRC to a metrics checkout}"
      log "build images offline"
      mkdir -p "$WORK/op/out" "$WORK/app"
      (cd "$ROOT" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o "$WORK/op/out/manager" ./cmd/manager \
        && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o "$WORK/op/out/tarantool-im" ./cmd/instance-manager)
      cat > "$WORK/op/Dockerfile" <<DOCKER
FROM ${ALPINE_IMAGE}
COPY out/manager /manager
COPY out/tarantool-im /tarantool-im
USER 65532:65532
ENTRYPOINT ["/manager"]
DOCKER
      cp -r "$VSHARD_SRC/vshard" "$WORK/app/vshard"
      cp -r "$METRICS_SRC/metrics" "$WORK/app/metrics"
      cat > "$WORK/app/Dockerfile" <<DOCKER
FROM ${TARANTOOL_IMAGE}
COPY vshard /opt/tarantool/.rocks/share/tarantool/vshard
COPY metrics /opt/tarantool/.rocks/share/tarantool/metrics
DOCKER
      cat > "$WORK/jobs.Dockerfile" <<DOCKER
FROM ${TARANTOOL_IMAGE}
USER root
ENTRYPOINT []
CMD ["/bin/sh"]
DOCKER
      "$CONTAINER_TOOL" build -q -t "$IMAGE_REPO/tarantool-operator:$IMAGE_TAG" "$WORK/op" >/dev/null
      "$CONTAINER_TOOL" build -q -t "$IMAGE_REPO/tarantool-app:$IMAGE_TAG" "$WORK/app" >/dev/null
      "$CONTAINER_TOOL" build -q -t "$IMAGE_REPO/tarantool-jobs:$IMAGE_TAG" -f "$WORK/jobs.Dockerfile" "$WORK" >/dev/null
      ;;
    *) fail "unknown E2E_IMAGES=$E2E_IMAGES" ;;
  esac
  log "import images into the cluster"
  for img in tarantool-operator tarantool-app tarantool-jobs; do
    "$CONTAINER_TOOL" save "$IMAGE_REPO/$img:$IMAGE_TAG" | $IMPORT_CMD >/dev/null
  done
}

wait_namespaces_gone() { # a previous run may still be terminating its namespaces
  local deadline=$((SECONDS + 180))
  while "${K[@]}" get ns "$APP_NS" >/dev/null 2>&1 || "${K[@]}" get ns "$TLS_NS" >/dev/null 2>&1 || "${K[@]}" get ns "$CRUD_NS" >/dev/null 2>&1 || "${K[@]}" get ns "$BACKUP_NS" >/dev/null 2>&1 || "${K[@]}" get ns "$SYS_NS" >/dev/null 2>&1; do
    ((SECONDS < deadline)) || fail "namespaces from a previous run are still terminating"
    sleep 3
  done
}

install_operator() {
  log "install the operator"
  wait_namespaces_gone
  for ns in "$APP_NS" "$TLS_NS" "$CRUD_NS" "$BACKUP_NS" "$ROLL_NS"; do
    "${K[@]}" create ns "$ns" --dry-run=client -o yaml | "${K[@]}" apply -f - >/dev/null
  done
  if ! "${K[@]}" get crd ttclusters.tarantool.example.org >/dev/null 2>&1; then CRDS_INSTALLED=1; fi
  "${H[@]}" upgrade --install tt-e2e "$ROOT/charts/tarantool-operator" -n "$SYS_NS" --create-namespace \
    --set image.repository="$IMAGE_REPO/tarantool-operator" --set image.tag="$IMAGE_TAG" \
    --set jobsImage.repository="$IMAGE_REPO/tarantool-jobs" --set jobsImage.tag="$IMAGE_TAG" \
    --set rbac.secretNamespaces[0]="$APP_NS" --set rbac.secretNamespaces[1]="$TLS_NS" --set rbac.secretNamespaces[2]="$CRUD_NS" --set rbac.secretNamespaces[3]="$BACKUP_NS" --set rbac.secretNamespaces[4]="$ROLL_NS" >/dev/null
  "${K[@]}" -n "$SYS_NS" rollout status deploy/tarantool-operator-lifecycle --timeout="$TIMEOUT" >/dev/null
}

install_cluster() {
  log "install the cluster"
  "${H[@]}" upgrade --install demo "$ROOT/charts/tarantool-cluster" -n "$APP_NS" \
    -f "$ROOT/charts/tarantool-cluster/examples/minimal.yaml" \
    --set image.repository="$IMAGE_REPO/tarantool-app" --set image.tag="$IMAGE_TAG" \
    --set jobsImage="$IMAGE_REPO/tarantool-jobs:$IMAGE_TAG" \
    --set storage.persistence.storageClassName="$STORAGE_CLASS" "$@" >/dev/null
}

scenario_fresh_cluster() {
  log "scenario: a fresh cluster becomes Ready and vshard is bootstrapped"
  wait_for "cluster Ready" cluster_ready
  wait_for "bootstrap finished" bootstrapped
  # The router learns the buckets in batches after the bootstrap, so poll.
  wait_for "all buckets known to the router" buckets_known
  router_eval 'return vshard.router.info().bucket'
  if "${K[@]}" -n "$APP_NS" get pvc -o name | grep -q '^persistentvolumeclaim/wal-'; then
    fail "a WAL volume exists while wal.enabled is false"
  fi
}

scenario_resources_roll() {
  log "scenario: a resources change replaces the storage pod and it comes back Ready"
  local before after
  before="$(pod_uid storages-001-0)"
  install_cluster --set storage.resources.requests.cpu=50m
  wait_for "the storage pod is replaced" bash -c "[[ \"\$(${K[*]} -n $APP_NS get pod storages-001-0 -o jsonpath='{.metadata.uid}' 2>/dev/null)\" != '$before' ]]"
  wait_for "the new storage pod is Ready" pod_ready storages-001-0
  after="$(pod_uid storages-001-0)"
  [[ "$before" != "$after" ]] || fail "pod uid did not change"
  wait_for "cluster Ready again" cluster_ready
}

scenario_pause() {
  log "scenario: a paused cluster ignores a spec change, and resumes after"
  "${K[@]}" -n "$APP_NS" annotate tarantoolcluster demo tarantool.example.org/reconciliationLoop=disabled --overwrite >/dev/null
  wait_for "phase ReconcilePaused" bash -c "[[ \"\$(${K[*]} -n $APP_NS get ttcluster demo -o jsonpath='{.status.phase}')\" == ReconcilePaused ]]"
  local before
  before="$(pod_uid storages-001-0)"
  install_cluster --set storage.resources.requests.cpu=60m
  sleep 20
  [[ "$(pod_uid storages-001-0)" == "$before" ]] || fail "the pod was replaced while the cluster was paused"
  "${K[@]}" -n "$APP_NS" annotate tarantoolcluster demo tarantool.example.org/reconciliationLoop- >/dev/null
  wait_for "the pod is replaced after resume" bash -c "[[ \"\$(${K[*]} -n $APP_NS get pod storages-001-0 -o jsonpath='{.metadata.uid}' 2>/dev/null)\" != '$before' ]]"
  wait_for "cluster Ready after resume" cluster_ready
}

# A certificate for the instances of a one router, one storage cluster. The
# instances reach each other as {pod}.{headless service}, so those names, and
# the fully qualified forms, are the subject alternative names.
make_tls_secret() {
  local d="$WORK/tls" ns="$TLS_NS" sans=""
  mkdir -p "$d"
  local h
  for h in routers-001-0.routers-001 storages-001-0.storages-001; do
    sans+="DNS:$h,DNS:$h.$ns.svc.cluster.local,"
  done
  sans+="DNS:localhost"
  openssl req -x509 -newkey rsa:2048 -nodes -days 2 -subj "/CN=e2e-ca" -keyout "$d/ca.key" -out "$d/ca.crt" 2>/dev/null
  openssl req -newkey rsa:2048 -nodes -subj "/CN=tarantool" -keyout "$d/tls.key" -out "$d/tls.csr" 2>/dev/null
  openssl x509 -req -in "$d/tls.csr" -CA "$d/ca.crt" -CAkey "$d/ca.key" -CAcreateserial -days 2 \
    -extfile <(printf 'subjectAltName=%s\n' "$sans") -out "$d/tls.crt" 2>/dev/null
  "${K[@]}" -n "$ns" create secret generic demo-tls \
    --from-file=tls.crt="$d/tls.crt" --from-file=tls.key="$d/tls.key" --from-file=ca.crt="$d/ca.crt" >/dev/null
}

tls_buckets_known() {
  "${K[@]}" -n "$TLS_NS" exec routers-001-0 -c tarantool -- sh -c "tarantool -e '
local nb = require(\"net.box\")
local c = nb.connect(\"routers-001-0.routers-001:3301?transport=ssl&ssl_ca_file=/etc/tarantool/tls/ca.crt\", {user = \"admin\", password = os.getenv(\"TT_ADMIN_CRED\")})
print(require(\"json\").encode(c:eval(\"return vshard.router.info().bucket\")))
os.exit()'" 2>&1 | grep -q '"unknown":0'
}

scenario_tls() {
  log "scenario: a cluster with iproto TLS becomes Ready and is bootstrapped over TLS"
  make_tls_secret
  "${H[@]}" upgrade --install demo "$ROOT/charts/tarantool-cluster" -n "$TLS_NS" \
    -f "$ROOT/charts/tarantool-cluster/examples/minimal.yaml" \
    --set image.repository="$IMAGE_REPO/tarantool-app" --set image.tag="$IMAGE_TAG" \
    --set jobsImage="$IMAGE_REPO/tarantool-jobs:$IMAGE_TAG" \
    --set storage.persistence.storageClassName="$STORAGE_CLASS" \
    --set tls.enabled=true --set tls.existingSecret=demo-tls >/dev/null
  wait_for "TLS cluster Ready" ready_in "$TLS_NS"
  wait_for "TLS buckets known over TLS" tls_buckets_known
  # A plain connection must be refused: the listener speaks only TLS.
  if "${K[@]}" -n "$TLS_NS" exec routers-001-0 -c tarantool -- sh -c "tarantool -e '
local nb = require(\"net.box\")
local c = nb.connect(\"routers-001-0.routers-001:3301\", {user = \"admin\", password = os.getenv(\"TT_ADMIN_CRED\"), wait_connected = 3})
os.exit(c:is_connected() and 0 or 1)'" >/dev/null 2>&1; then
    fail "a plain iproto connection succeeded while TLS is enabled"
  fi
}

crud_storage_running() {
  "${K[@]}" -n "$CRUD_NS" exec routers-001-0 -c tarantool -- sh -c "tarantool -e '
local nb = require(\"net.box\")
local c = nb.connect(\"routers-001-0.routers-001:3301\", {user = \"admin\", password = os.getenv(\"TT_ADMIN_CRED\")})
print(require(\"json\").encode(c:eval(\"return require(\\\"crud\\\").storage_info()\")))
os.exit()'" 2>&1 | grep -q '"status":"running"'
}

# The shipped crud example, with the crud rock from the reference app image.
scenario_crud() {
  log "scenario: the crud example (examples/ce.yaml) runs and crud reaches its storage"
  "${H[@]}" upgrade --install demo "$ROOT/charts/tarantool-cluster" -n "$CRUD_NS" \
    -f "$ROOT/charts/tarantool-cluster/examples/ce.yaml" \
    --set image.repository="$IMAGE_REPO/tarantool-app" --set image.tag="$IMAGE_TAG" \
    --set jobsImage="$IMAGE_REPO/tarantool-jobs:$IMAGE_TAG" \
    --set storage.persistence.storageClassName="$STORAGE_CLASS" >/dev/null
  wait_for "crud cluster Ready" ready_in "$CRUD_NS"
  wait_for "crud storage_info reports running" crud_storage_running
}

# An S3 endpoint for the backup scenario: rclone, which the jobs image already
# carries, serves a directory over the S3 protocol. A top-level directory is a bucket.
install_s3_stand() {
  "${K[@]}" -n "$BACKUP_NS" apply -f - >/dev/null <<YAML
apiVersion: apps/v1
kind: Deployment
metadata: {name: s3}
spec:
  replicas: 1
  selector: {matchLabels: {app: s3}}
  template:
    metadata: {labels: {app: s3}}
    spec:
      containers:
        - name: rclone
          image: $IMAGE_REPO/tarantool-jobs:$IMAGE_TAG
          imagePullPolicy: IfNotPresent
          command: ["sh", "-c", "mkdir -p /data/backups && exec rclone serve s3 /data --auth-key e2eaccess,e2esecretkey1 --addr :9000"]
          volumeMounts: [{name: data, mountPath: /data}]
      volumes: [{name: data, emptyDir: {}}]
---
apiVersion: v1
kind: Service
metadata: {name: s3}
spec:
  selector: {app: s3}
  ports: [{port: 9000, targetPort: 9000}]
---
apiVersion: v1
kind: Secret
metadata: {name: demo-s3}
stringData:
  AWS_ACCESS_KEY_ID: e2eaccess
  AWS_SECRET_ACCESS_KEY: e2esecretkey1
  RCLONE_S3_ENDPOINT: http://s3:9000
  RCLONE_S3_PROVIDER: Minio
  RCLONE_S3_FORCE_PATH_STYLE: "true"
  AWS_REGION: us-east-1
YAML
  "${K[@]}" -n "$BACKUP_NS" rollout status deploy/s3 --timeout="$TIMEOUT" >/dev/null
}

# Evaluate Lua on the storage instance of the backup cluster, using the
# admin credential the pod already holds in its own environment.
storage_eval() {
  local body="$1" pod="${2:-storages-001-0}" svc="${3:-storages-001}"
  {
    printf 'local nb = require("net.box")\n'
    printf 'local c = nb.connect("%s.%s:3301", {user = "admin", password = os.getenv("TT_ADMIN_CRED")})\n' "$pod" "$svc"
    printf 'print(require("json").encode({c:eval([==[%s]==])}))\nos.exit()\n' "$body"
  } | "${K[@]}" -n "$BACKUP_NS" exec -i "$pod" -c tarantool -- sh -c 'cat > /tmp/eval.lua; tarantool -e "dofile(\"/tmp/eval.lua\")" 2>&1'
}

backup_phase() { "${K[@]}" -n "$BACKUP_NS" get tarantoolbackup b1 -o jsonpath='{.status.phase}' 2>/dev/null; }
backup_succeeded() { [[ "$(backup_phase)" == Succeeded ]]; }
backup_objects_exist() {
  local files
  files="$("${K[@]}" -n "$BACKUP_NS" exec deploy/s3 -- find /data/backups -type f 2>/dev/null)"
  grep -q "manifest.json" <<<"$files" && grep -q "\.snap" <<<"$files"
}

install_backup_cluster() {
  "${H[@]}" upgrade --install demo "$ROOT/charts/tarantool-cluster" -n "$BACKUP_NS" \
    -f "$ROOT/charts/tarantool-cluster/examples/minimal.yaml" \
    --set image.repository="$IMAGE_REPO/tarantool-app" --set image.tag="$IMAGE_TAG" \
    --set jobsImage="$IMAGE_REPO/tarantool-jobs:$IMAGE_TAG" \
    --set storage.persistence.storageClassName="$STORAGE_CLASS" "$@" >/dev/null
}

scenario_backup() {
  log "scenario: a one-shot TarantoolBackup copies the storage files to S3"
  install_s3_stand
  install_backup_cluster
  wait_for "backup cluster Ready" ready_in "$BACKUP_NS"
  storage_eval "box.schema.space.create('e2e', {if_not_exists=true}); box.space.e2e:create_index('pk', {if_not_exists=true}); box.space.e2e:replace({1, 'kept'}); return true" >/dev/null
  "${K[@]}" -n "$BACKUP_NS" apply -f - >/dev/null <<'YAML'
apiVersion: tarantool.example.org/v1alpha1
kind: TarantoolBackup
metadata: {name: b1}
spec:
  clusterName: demo
  destination: s3://backups/demo
  s3SecretRef: demo-s3
YAML
  wait_for "the backup Job to finish" backup_succeeded
  wait_for "the snapshot and the manifest in the bucket" backup_objects_exist
  # box.backup must be released, or the next backup fails with "already in progress".
  storage_eval "box.backup.start(); box.backup.stop(); return true" | grep -q "true" || fail "box.backup is still held after the backup"
  restore_into_the_running_cluster
  scheduled_backup_runs
}

scheduled_objects_exist() {
  "${K[@]}" -n "$BACKUP_NS" exec deploy/s3 -- find /data/backups/scheduled -name manifest.json 2>/dev/null | grep -q manifest.json
}
cronjob_exists() { [[ -n "$("${K[@]}" -n "$BACKUP_NS" get cronjob -o name 2>/dev/null)" ]]; }

# The schedule on the cluster spec is a CronJob. Run it every minute and wait for a run.
scheduled_backup_runs() {
  log "scenario: the scheduled backup on the cluster spec runs and writes to S3"
  install_backup_cluster --set backup.destination=s3://backups/scheduled --set backup.s3SecretName=demo-s3 \
    --set backup.boxBackup.enabled=true --set 'backup.boxBackup.schedule=* * * * *'
  wait_for "the backup CronJob" cronjob_exists
  wait_for "a scheduled run in the bucket" scheduled_objects_exist
  restore_two_shards
}

shard_rows() { storage_eval "return box.space.e2e:select()" "$1" "${1%-0}" 2>/dev/null; }
both_shards_as_backed_up() {
  [[ "$(shard_rows storages-001-0)" == '[[[1,"a"]]]' && "$(shard_rows storages-002-0)" == '[[[1,"b"]]]' ]]
}
second_shard_ready() { pod_ready_in "$BACKUP_NS" storages-002-0 && ready_in "$BACKUP_NS"; }
named_phase() { "${K[@]}" -n "$BACKUP_NS" get "$1" "$2" -o jsonpath='{.status.phase}' 2>/dev/null; }
b2_succeeded() { [[ "$(named_phase tarantoolbackup b2)" == Succeeded ]]; }
r2_succeeded() { [[ "$(named_phase tarantoolrestore r2)" == Succeeded ]]; }

# Two shards: back up both, change both, restore, and expect each shard to get
# its own rows back.
restore_two_shards() {
  log "scenario: a restore of two shards brings each shard's own rows back"
  "${H[@]}" upgrade --install demo "$ROOT/charts/tarantool-cluster" -n "$BACKUP_NS" \
    -f "$ROOT/charts/tarantool-cluster/examples/minimal.yaml" \
    -f "$ROOT/charts/tarantool-cluster/examples/two-shards.yaml" \
    --set image.repository="$IMAGE_REPO/tarantool-app" --set image.tag="$IMAGE_TAG" \
    --set jobsImage="$IMAGE_REPO/tarantool-jobs:$IMAGE_TAG" \
    --set storage.persistence.storageClassName="$STORAGE_CLASS" >/dev/null
  wait_for "the second shard Ready" second_shard_ready
  local pod label
  for label in storages-001-0:a storages-002-0:b; do
    pod="${label%%:*}"
    storage_eval "box.schema.space.create('e2e', {if_not_exists=true}); box.space.e2e:create_index('pk', {if_not_exists=true}); box.space.e2e:replace({1, '${label#*:}'}); return true" "$pod" "${pod%-0}" >/dev/null
  done
  "${K[@]}" -n "$BACKUP_NS" apply -f - >/dev/null <<'YAML'
apiVersion: tarantool.example.org/v1alpha1
kind: TarantoolBackup
metadata: {name: b2}
spec:
  clusterName: demo
  destination: s3://backups/shards
  s3SecretRef: demo-s3
YAML
  wait_for "the two-shard backup" b2_succeeded
  for pod in storages-001-0 storages-002-0; do
    storage_eval "box.space.e2e:replace({1, 'changed'}); box.space.e2e:replace({2, 'extra'}); return true" "$pod" "${pod%-0}" >/dev/null
  done
  "${K[@]}" -n "$BACKUP_NS" apply -f - >/dev/null <<'YAML'
apiVersion: tarantool.example.org/v1alpha1
kind: TarantoolRestore
metadata: {name: r2}
spec:
  clusterName: demo
  destination: s3://backups/shards
  s3SecretRef: demo-s3
YAML
  wait_for "the two-shard restore" r2_succeeded
  wait_for "the storage to be released" storage_not_held
  wait_for "both shards to hold their own backed up rows" both_shards_as_backed_up
}

restore_phase() { "${K[@]}" -n "$BACKUP_NS" get tarantoolrestore r1 -o jsonpath='{.status.phase}' 2>/dev/null; }
restore_succeeded() { [[ "$(restore_phase)" == Succeeded ]]; }
space_is_as_backed_up() { [[ "$(storage_eval "return box.space.e2e:select()" 2>/dev/null)" == '[[[1,"kept"]]]' ]]; }
storage_not_held() { [[ -z "$("${K[@]}" -n "$BACKUP_NS" get ttcluster demo -o jsonpath='{.metadata.annotations.tarantool\.example\.org/restore-in-progress}')" ]]; }

# Change the data after the backup, restore, and expect the backed up rows back.
restore_into_the_running_cluster() {
  log "scenario: a TarantoolRestore on the running cluster brings the backed up data back"
  storage_eval "box.space.e2e:replace({1, 'changed'}); box.space.e2e:replace({2, 'extra'}); return true" >/dev/null
  "${K[@]}" -n "$BACKUP_NS" apply -f - >/dev/null <<'YAML'
apiVersion: tarantool.example.org/v1alpha1
kind: TarantoolRestore
metadata: {name: r1}
spec:
  clusterName: demo
  destination: s3://backups/demo
  s3SecretRef: demo-s3
YAML
  wait_for "the restore to succeed" restore_succeeded
  wait_for "the storage to be released" storage_not_held
  wait_for "the storage pod Ready again" pod_ready_in "$BACKUP_NS" storages-001-0
  wait_for "the data to be the backed up data" space_is_as_backed_up
}

# Three instances of one shard. A resources change rolls every pod. The roll
# gate lets a pod go only while the other two are Ready, so at most one pod may
# be missing or not Ready at any sample, and election must leave one writable
# leader at the end.
ROLL_PODS=(storages-001-0 storages-001-1 storages-001-2)

roll_eval() { # pod, lua body
  {
    printf 'local nb = require("net.box")\n'
    printf 'local c = nb.connect("%s.storages-001:3301", {user = "admin", password = os.getenv("TT_ADMIN_CRED")})\n' "$1"
    printf 'print(require("json").encode({c:eval([==[%s]==])}))\nos.exit()\n' "$2"
  } | "${K[@]}" -n "$ROLL_NS" exec -i "$1" -c tarantool -- sh -c 'cat > /tmp/eval.lua; tarantool -e "dofile(\"/tmp/eval.lua\")" 2>&1'
}

roll_ready_count() {
  local n=0 pod
  for pod in "${ROLL_PODS[@]}"; do
    [[ "$("${K[@]}" -n "$ROLL_NS" get pod "$pod" -o jsonpath='{.status.containerStatuses[?(@.name=="tarantool")].ready}' 2>/dev/null)" == "true" ]] && n=$((n + 1))
  done
  echo "$n"
}

roll_uids() {
  local pod
  for pod in "${ROLL_PODS[@]}"; do
    "${K[@]}" -n "$ROLL_NS" get pod "$pod" -o jsonpath='{.metadata.uid}' 2>/dev/null
    printf ' '
  done
}

roll_writable_pods() { # pods that accept writes
  local pod
  for pod in "${ROLL_PODS[@]}"; do
    [[ "$(roll_eval "$pod" "return box.info.ro" 2>/dev/null)" == "[false]" ]] && echo "$pod"
  done
}

rolled_row_on() { [[ "$(roll_eval "$1" "return box.space.rolled ~= nil and box.space.rolled:get(1)[2] or box.NULL")" == '["x"]' ]]; }
one_writable_leader() { [[ "$(roll_writable_pods | wc -l)" == 1 ]]; }
roll_cluster_ready() { ready_in "$ROLL_NS"; }

scenario_multi_replica_roll() {
  log "scenario: a roll of three replicas takes one pod down at a time and keeps one leader"
  "${H[@]}" upgrade --install demo "$ROOT/charts/tarantool-cluster" -n "$ROLL_NS" \
    -f "$ROOT/charts/tarantool-cluster/examples/minimal.yaml" \
    -f "$ROOT/charts/tarantool-cluster/examples/three-replicas.yaml" \
    --set image.repository="$IMAGE_REPO/tarantool-app" --set image.tag="$IMAGE_TAG" \
    --set jobsImage="$IMAGE_REPO/tarantool-jobs:$IMAGE_TAG" \
    --set storage.persistence.storageClassName="$STORAGE_CLASS" >/dev/null
  WAIT_SECONDS=420 wait_for "three storage pods Ready and the cluster Ready" bash -c "[[ \"\$(${K[*]} -n $ROLL_NS get ttcluster demo -o jsonpath='{.status.ready}' 2>/dev/null)\" == true ]]"
  [[ "$(roll_ready_count)" == 3 ]] || fail "expected three Ready storage pods"
  WAIT_SECONDS=120 wait_for "exactly one writable leader" one_writable_leader

  local before after unavailable worst=0 deadline
  before="$(roll_uids)"
  "${H[@]}" upgrade --install demo "$ROOT/charts/tarantool-cluster" -n "$ROLL_NS" \
    -f "$ROOT/charts/tarantool-cluster/examples/minimal.yaml" \
    -f "$ROOT/charts/tarantool-cluster/examples/three-replicas.yaml" \
    --set image.repository="$IMAGE_REPO/tarantool-app" --set image.tag="$IMAGE_TAG" \
    --set jobsImage="$IMAGE_REPO/tarantool-jobs:$IMAGE_TAG" \
    --set storage.persistence.storageClassName="$STORAGE_CLASS" \
    --set storage.resources.requests.cpu=50m >/dev/null
  deadline=$((SECONDS + 900))
  while :; do
    unavailable=$((3 - $(roll_ready_count)))
    ((unavailable > worst)) && worst=$unavailable
    ((unavailable <= 1)) || fail "$unavailable of 3 storage pods were not Ready at once during the roll"
    after="$(roll_uids)"
    if [[ "$after" != "$before" ]]; then
      local changed=0 i
      read -ra b <<<"$before"
      read -ra a <<<"$after"
      for i in 0 1 2; do [[ "${a[$i]:-}" != "${b[$i]}" ]] && changed=$((changed + 1)); done
      [[ "$changed" == 3 && "$unavailable" == 0 ]] && break
    fi
    ((SECONDS < deadline)) || fail "timed out waiting for all three pods to be replaced"
    sleep 1
  done
  ((worst == 1)) || fail "the roll never took a pod down (worst=$worst), so the gate was not exercised"
  WAIT_SECONDS=300 wait_for "the cluster Ready after the roll" roll_cluster_ready
  WAIT_SECONDS=180 wait_for "exactly one writable leader after the roll" one_writable_leader
  local leader
  leader="$(roll_writable_pods)"
  roll_eval "$leader" "box.schema.space.create('rolled', {if_not_exists = true}); box.space.rolled:create_index('pk', {if_not_exists = true}); box.space.rolled:replace({1, 'x'}); return true" >/dev/null
  local pod
  for pod in "${ROLL_PODS[@]}"; do
    wait_for "the row replicated to $pod" rolled_row_on "$pod"
  done
}

log "context: $E2E_CONTEXT"
build_images
install_operator
needs_default_cluster=0
for sc in $SCENARIOS; do [[ "$sc" == tls || "$sc" == crud || "$sc" == backup || "$sc" == multi_replica_roll ]] || needs_default_cluster=1; done
[[ "$needs_default_cluster" == 1 ]] && install_cluster
for sc in $SCENARIOS; do "scenario_${sc}"; done
log "all scenarios passed"
