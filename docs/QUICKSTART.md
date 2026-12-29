# Quickstart

This walks through a minimal cluster, one router and one storage instance, on a local k3s or kind cluster. Every command here ran against k3s while the end-to-end test was written.

## Prerequisites

- A Kubernetes cluster with a StorageClass (`kubectl get storageclass`). k3s ships `local-path`. kind ships `standard`.
- `kubectl`, `helm` 3.x, and `podman` or `docker`.
- Network access for the first image build.

## 1. Build the images

```bash
make images CONTAINER_TOOL=podman IMAGE_REGISTRY=localhost/ IMAGE_TAG=dev
```

This builds `tarantool-operator`, `tarantool-jobs` and `tarantool-app`. See the README for what each contains.

## 2. Make the images visible to the cluster

A local cluster has its own image store, so the images must be loaded into it.

k3s:

```bash
for i in tarantool-operator tarantool-jobs tarantool-app; do
  podman save localhost/$i:dev | sudo k3s ctr images import -
done
```

kind:

```bash
for i in tarantool-operator tarantool-jobs tarantool-app; do
  podman save localhost/$i:dev -o /tmp/$i.tar && kind load image-archive /tmp/$i.tar
done
```

For a remote cluster, push the images to a registry the nodes can pull from and set `IMAGE_REGISTRY` to it.

## 3. Install the operator

Create the namespace for the cluster first. The chart creates a Role in every namespace listed in `rbac.secretNamespaces`, and the namespace must exist.

```bash
kubectl create namespace tarantool-demo

helm upgrade --install tarantool-operator ./charts/tarantool-operator \
  -n tarantool-system --create-namespace \
  --set image.repository=localhost/tarantool-operator --set image.tag=dev \
  --set jobsImage.repository=localhost/tarantool-jobs --set jobsImage.tag=dev \
  --set rbac.secretNamespaces[0]=tarantool-demo

kubectl -n tarantool-system rollout status deploy/tarantool-operator-lifecycle
```

The chart installs the CRDs. The operator reads Secrets only in the namespaces you list.

## 4. Create a cluster

```bash
helm upgrade --install demo ./charts/tarantool-cluster -n tarantool-demo \
  -f charts/tarantool-cluster/examples/minimal.yaml \
  --set image.repository=localhost/tarantool-app --set image.tag=dev \
  --set jobsImage=localhost/tarantool-jobs:dev \
  --set storage.persistence.storageClassName=local-path
```

Use your own class for `storageClassName`. The chart refuses to render without one.

The chart creates a `TarantoolCluster`, a `TarantoolStorage`, a `TarantoolRouters` and a client password Secret. The operator turns them into a platform `TtCluster` and one `TtReplicaset` per shard, then creates the pods.

```bash
kubectl -n tarantool-demo get tarantoolclusters,ttclusters,ttreplicasets,pods,pvc
```

The pods are named `routers-001-0` and `storages-001-0`. Replicaset objects are `routers-001` and `storages-001`, and each has a headless Service of the same name.

## 5. Check it works

Wait for the cluster to report Ready. The operator reports Ready only after the config is published, vshard is bootstrapped and the pods are Ready.

```bash
kubectl -n tarantool-demo get ttcluster demo \
  -o jsonpath='{.status.phase} ready={.status.ready}{"\n"}'
```

Ask the router for the bucket state. The router learns the buckets in batches after the bootstrap, so `unknown` falls to 0 within a few seconds:

```bash
kubectl -n tarantool-demo exec routers-001-0 -c tarantool -- sh -c 'tarantool -e "
local nb = require(\"net.box\")
local c = nb.connect(\"routers-001-0.routers-001:3301\", {user = \"admin\", password = os.getenv(\"TT_ADMIN_CRED\")})
print(require(\"json\").encode(c:eval(\"return vshard.router.info().bucket\")))
os.exit()"'
```

Expect `{"available_rw":30000,"available_ro":0,"unknown":0,"unreachable":0}`.

## 6. Change something

Raise a resource request and watch one pod get replaced:

```bash
helm upgrade demo ./charts/tarantool-cluster -n tarantool-demo --reuse-values \
  --set storage.resources.requests.cpu=50m
kubectl -n tarantool-demo get pods -w
```

The operator deletes a pod only when every other pod of its replicaset is Ready, and waits for the replacement before the next one.

Freeze the cluster before maintenance:

```bash
kubectl -n tarantool-demo annotate tarantoolcluster demo tarantool.example.org/reconciliationLoop=disabled
kubectl -n tarantool-demo annotate tarantoolcluster demo tarantool.example.org/reconciliationLoop-
```

While the annotation is set, the phase is `ReconcilePaused`, nothing is created, rolled or deleted, and backups and restores wait.

## 7. Clean up

```bash
helm -n tarantool-demo uninstall demo
kubectl -n tarantool-demo delete pvc --all     # PVCs are retained on delete by default
helm -n tarantool-system uninstall tarantool-operator
kubectl delete -f charts/tarantool-operator/files/crds/
kubectl delete namespace tarantool-demo tarantool-system
```

## Use the crud roles

`examples/ce.yaml` configures the `roles.crud-router` and `roles.crud-storage` roles. The app image must contain the `crud` rock. `Dockerfile.tarantool` installs it, and the end-to-end run installs this example from that image and checks that `crud.storage_info()` reports the storage as running.

## Run the end-to-end test

```bash
E2E_CONTEXT=<kube context> make e2e-k3s
```

It needs an explicit context so it never runs against a cluster by accident. See the header of `test/e2e/k3s.sh` for the image options, including a build from local sources when the machine has no network.
