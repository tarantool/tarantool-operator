# Tarantool CE operator Implementation Plan

> **For Claude:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task.

**Goal:** Turn a pruned copy of tdb-operator into an open-source operator for Tarantool Community Edition 3.x with no closed-source inputs.

**Architecture:** Approach A from the design doc (`2026-10-02-tarantool-ce-operator-design.md`). Import the snapshot, rename the module, API group and kinds, fix the pipeline bug, then delete everything that needs Tarantool EE or a closed input. A `verify-open` script drives the cleanup: it starts failing and reaches zero by the last task.

**Tech Stack:** Go 1.26, controller-runtime, controller-gen, Helm 3, podman, k3s or kind, GitHub Actions. Tarantool CE 3.x as the operand.

**Conventions:**

- Source tree: `SRC=/home/boris/dev/github/tarantool/tdb-operator`. New repo: `/home/boris/dev/github/tarantool-operator` (called the repo below). Run every command from the repo root unless a step says otherwise.
- Commits are GPG signed and the pinentry prompt needs a terminal. Every commit step is a command the user runs with the `!` prefix. Do not use `--no-gpg-sign`.
- Every commit message ends with the trailer `Co-Authored-By: Claude Sonnet 5.5 <noreply@anthropic.com>`.
- Chart rendering is not expected to work between Task 1 and Task 8. Charts are gated from Task 8 on.
- Placeholders: module `tarantool-operator`, API group `tarantool.example.org`.

---

## Task 0: Preconditions

**Step 1: Check the tools**

Run: `go version && podman --version && kubectl version --client && helm version --short`
Expected: Go 1.26.x, podman 5.x, kubectl, helm 3.x. If `helm` is missing: `nix shell nixpkgs#kubernetes-helm`.

**Step 2: Check network access to the Go proxy and controller-gen**

Run: `GOFLAGS=-mod=mod go list -m github.com/tarantool/go-config/v2@v2.0.1 && go run sigs.k8s.io/controller-tools/cmd/controller-gen@v0.16.5 --version`
Expected: both print a version. This also confirms the module graph needs no private host.

---

## Task 1: Import the snapshot

**Files:**
- Create: everything under the repo root except the exclusions below.

**Step 1: Copy the tree**

```bash
SRC=/home/boris/dev/github/tarantool/tdb-operator
rsync -a \
  --exclude '.git' --exclude 'bin/' --exclude 'demo.md' --exclude 'demo-*.yaml' \
  --exclude '*.tgz' --exclude '.gitlab-ci.yml' --exclude 'scripts/stand-*' \
  --exclude 'go-arch-lint-graph.svg' --exclude 'coverage.*' \
  "$SRC"/ ./
```

The `*.tgz` subcharts are stale and Task 8 folds them. `demo.md` and the two demo values files are references for the quickstart in Task 11. Keep them in `$SRC`.

**Step 2: Confirm the copy builds before any change**

Run: `go build ./... && echo BUILD_OK`
Expected: `BUILD_OK`. If a package fails, stop. The snapshot must build as-is.

**Step 3: Do not commit yet**

The first code commit comes at the end of Task 3 and contains the import, the renames and the fix.

---

## Task 2: Rename the module and the API group

**Files:**
- Modify: every file containing the old module path or the old group (332 and 104 files in the source).
- Rename: `config/crd/bases/tarantooldb.dataplatform.vk.team_*.yaml`

**Step 1: Rename the module path**

```bash
OLD=gitlab.corp.mail.ru/infra/paas/data-platform/tdb-operator
grep -rIl "$OLD" --exclude-dir=.git . | xargs sed -i "s#$OLD#tarantool-operator#g"
head -1 go.mod
```

Expected: `module tarantool-operator`.

**Step 2: Rename the API group and the annotation domain**

```bash
grep -rIl 'tarantooldb\.dataplatform\.vk\.team' --exclude-dir=.git . \
  | xargs sed -i 's#tarantooldb\.dataplatform\.vk\.team#tarantool.example.org#g'
grep -rIl 'operator\.dataplatform\.vk\.team' --exclude-dir=.git . \
  | xargs sed -i 's#operator\.dataplatform\.vk\.team#operator.tarantool.example.org#g'
for f in config/crd/bases/tarantooldb.dataplatform.vk.team_*; do
  mv "$f" "${f/tarantooldb.dataplatform.vk.team/tarantool.example.org}"
done
```

The `queue.` and `columnstore.` groups stay for now. Task 4 deletes them.

**Step 3: Regenerate and build**

```bash
make generate
go build ./... && echo BUILD_OK
```

Expected: `BUILD_OK`. `make generate` rewrites the CRDs with the new group. If controller-gen complains about a module path without a dot, set `-mod=mod` in the `CONTROLLER_GEN` line of the Makefile and retry.

**Step 4: Run the tests**

Run: `go test ./... -count=1 2>&1 | tail -30`
Expected: all packages `ok`. Record any package that fails on the pristine snapshot. Failures that also occur in `$SRC` are not caused by the rename. Check with `(cd $SRC && go test ./<pkg> -count=1)`.

---

## Task 3: Fix the pipeline bug (the first commit)

Background: `operators/tt/controller/cluster_pipeline.go` passes a `*workload.ClusterEnsurer` as `Workloads`. Three places cast it with `.(*workload.Reconciler)`:
`pkg/sdk/pipeline/pipeline_steps.go:92`, `pkg/sdk/pipeline/config.go:26`, `pkg/sdk/pipeline/post.go:26`.
The cast fails for the wrapper type, so the recovery gates, the config phase and the post-config phase never run on the multi-CR path.

`ClusterEnsurer.ReconcileAll` runs only `ReconcileCluster`. The full `Reconciler.ReconcileAll` also reconciles storage and router pods, which the replicaset controller owns. So the fix unwraps the wrapper for the config phases and keeps calling `ReconcileAll` on the original value.

**Files:**
- Create: `pkg/sdk/workload/reconciler_of.go`
- Create: `pkg/sdk/workload/reconciler_of_test.go`
- Modify: `pkg/sdk/pipeline/pipeline_steps.go:92`, `pkg/sdk/pipeline/config.go:26`, `pkg/sdk/pipeline/post.go:26`
- Modify: `pkg/sdk/pipeline/pipeline_integration_test.go` (append a test)
- Modify: `docs/plans/2026-10-02-tarantool-ce-operator-design.md` (fix the description of the fix)

**Step 1: Write the failing regression test**

Append to `pkg/sdk/pipeline/pipeline_integration_test.go`, and add the import `apierrors "k8s.io/apimachinery/pkg/api/errors"`:

```go
// TestReconcile_ClusterEnsurer_RunsConfigPhase guards the multi-CR wiring.
// operators/tt passes a *workload.ClusterEnsurer as Workloads. The config phase
// must still run, and the wrapper must keep reconciling cluster-wide objects only.
func TestReconcile_ClusterEnsurer_RunsConfigPhase(t *testing.T) {
	t.Parallel()
	scheme := coverScheme(t)
	h := integrationHandle()
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, clientCredSecret(h)).Build()
	wr := &workload.Reconciler{Client: c, Scheme: scheme, MaxPodDeletesPerReconcile: 2}
	r := &Reconciler{Options: sdktypes.PipelineOptions{
		Client: c, Scheme: scheme, Hooks: integrationHooks{}, Sink: &coverSink{},
		Workloads: &workload.ClusterEnsurer{Reconciler: wr}, JobsImage: "jobs:1", Labels: h.Labels,
		DisableUpgrade: true, DisableRebalance: true,
	}}
	if _, err := r.Reconcile(context.Background(), h); err != nil {
		t.Fatalf("reconcile: %v", err)
	}

	assertObjectExists(t, c, &corev1.ConfigMap{}, config.ConfigMapName(h), "ns")
	anns := h.Object.GetAnnotations()
	if anns == nil || anns[config.AnnotationConfigPublished] == "" {
		t.Fatal("config phase did not run: missing config publish fingerprint annotation")
	}

	var pod corev1.Pod
	key := types.NamespacedName{Name: "demo-storage-0-0", Namespace: "ns"}
	if err := c.Get(context.Background(), key, &pod); !apierrors.IsNotFound(err) {
		t.Fatalf("ClusterEnsurer must not create storage pods, got err=%v", err)
	}
}
```

**Step 2: Run it and watch it fail**

Run: `go test ./pkg/sdk/pipeline/ -run TestReconcile_ClusterEnsurer_RunsConfigPhase -v`
Expected: FAIL with `config phase did not run: missing config publish fingerprint annotation`. If it passes, the test does not reproduce the bug. Stop and investigate.

**Step 3: Write the failing unit test for the helper**

Create `pkg/sdk/workload/reconciler_of_test.go`:

```go
package workload

import (
	"context"
	"testing"

	"tarantool-operator/pkg/sdk/cluster"
)

type otherEnsurer struct{}

func (otherEnsurer) ReconcileAll(context.Context, *cluster.Handle) error { return nil }
func (otherEnsurer) IsWorkloadsIncomplete() bool                          { return false }

func TestReconcilerOf(t *testing.T) {
	t.Parallel()
	wr := &Reconciler{}
	cases := []struct {
		name string
		in   any
		want *Reconciler
	}{
		{"reconciler", wr, wr},
		{"cluster ensurer", &ClusterEnsurer{Reconciler: wr}, wr},
		{"nil cluster ensurer", (*ClusterEnsurer)(nil), nil},
		{"nil value", nil, nil},
		{"unrelated ensurer", otherEnsurer{}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := ReconcilerOf(tc.in); got != tc.want {
				t.Fatalf("ReconcilerOf(%s) = %p, want %p", tc.name, got, tc.want)
			}
		})
	}
}
```

Run: `go test ./pkg/sdk/workload/ -run TestReconcilerOf -v`
Expected: FAIL to compile with `undefined: ReconcilerOf`.

**Step 4: Add the helper**

Create `pkg/sdk/workload/reconciler_of.go`:

```go
package workload

// ReconcilerOf returns the *Reconciler behind a workload Ensurer.
//
// The pipeline needs the concrete Reconciler for the recovery, config and
// post-config phases. Callers pass either a *Reconciler or a *ClusterEnsurer,
// which wraps one and runs only the cluster-wide workloads. Any other value
// yields nil, and those phases are skipped.
func ReconcilerOf(ensurer any) *Reconciler {
	switch e := ensurer.(type) {
	case *Reconciler:
		return e
	case *ClusterEnsurer:
		if e == nil {
			return nil
		}
		return e.Reconciler
	default:
		return nil
	}
}
```

Run: `go test ./pkg/sdk/workload/ -run TestReconcilerOf -v`
Expected: PASS.

**Step 5: Use the helper at the three call sites**

`pkg/sdk/pipeline/pipeline_steps.go`, in `reconcileWorkloadsPhase`:

```go
// before
wr, _ := opt.Workloads.(*workload.Reconciler)
// after
wr := workload.ReconcilerOf(opt.Workloads)
```

`pkg/sdk/pipeline/post.go`, in `reconcilePost`:

```go
// before
wr, _ := opt.Workloads.(*workload.Reconciler)
// after
wr := workload.ReconcilerOf(opt.Workloads)
```

`pkg/sdk/pipeline/config.go`, in `reconcileConfig`:

```go
// before
wr, ok := opt.Workloads.(*workload.Reconciler)
if !ok || wr == nil {
	return step, nil
}
// after
wr := workload.ReconcilerOf(opt.Workloads)
if wr == nil {
	return step, nil
}
```

Keep `ens.ReconcileAll(ctx, h)` in `reconcileWorkloadsPhase` calling the original `Ensurer`, not `wr`.

**Step 6: Run the regression test, then everything**

Run: `go test ./pkg/sdk/pipeline/ -run TestReconcile_ClusterEnsurer_RunsConfigPhase -v`
Expected: PASS.

Run: `go vet ./... && go test ./... -count=1 2>&1 | tail -30`
Expected: all `ok`. The recovery gates (PVC replace, pod bounce) now also run on the multi-CR path, because they use the same `wr`. If a test in `operators/tt` now fails, read it before changing it. It may have relied on the gates being skipped.

**Step 7: Correct the design doc**

In `docs/plans/2026-10-02-tarantool-ce-operator-design.md`, replace the sentence
"The clean fix passes the underlying `*workload.Reconciler` to the pipeline." with:
"The fix adds `workload.ReconcilerOf`, which unwraps `*ClusterEnsurer` for the recovery, config and post-config phases. `ReconcileAll` keeps running on the original ensurer, because the wrapper deliberately reconciles cluster-wide objects only."

**Step 8: Commit (user runs it)**

```bash
git add -A
git commit -m "feat: import tdb-operator snapshot, rename module and group, fix pipeline config phase" \
  -m "Import without history. Module is now tarantool-operator and the API group tarantool.example.org (placeholders). Fix the pipeline cast that skipped the recovery, config and post-config phases for ClusterEnsurer through workload.ReconcilerOf, with a regression test." \
  -m "Co-Authored-By: Claude Sonnet 5.5 <noreply@anthropic.com>"
```

---

## Task 4: Add `verify-open` (red on purpose)

**Files:**
- Create: `scripts/verify-open.sh`
- Modify: `Makefile`

**Step 1: Write the script**

```bash
#!/usr/bin/env bash
# Fails when a closed-source or corp-bound input appears in the tree.
set -euo pipefail
cd "$(dirname "$0")/.."

patterns='corp\.mail\.ru|mail\.ru|devmail\.ru|vk\.team|vkcs|vkteam|VKDPDEV|redos|red-soft|registry-gitlab|app\.vshard_bootstrapper|/app/tarantooldb|tarantooldb|\bTCM\b|\btcm\b'

hits=$(grep -rInE "$patterns" \
  --exclude-dir=.git --exclude-dir=plans \
  --exclude=verify-open.sh --exclude=go.sum . || true)

if [ -n "$hits" ]; then
  echo "$hits" | cut -d: -f1 | sort | uniq -c | sort -rn | head -40
  echo "verify-open: $(echo "$hits" | wc -l) closed or corp-bound references found" >&2
  exit 1
fi
echo "verify-open: clean"
```

`docs/plans` is excluded because the design and plan documents name the closed items on purpose.

**Step 2: Add the make target**

In `Makefile`, add `verify-open` to `.PHONY` and:

```make
verify-open:
	bash ./scripts/verify-open.sh
	GOPRIVATE= GOFLAGS=-mod=readonly go build ./...
```

**Step 3: Run it and record the baseline**

Run: `chmod +x scripts/verify-open.sh && make verify-open 2>&1 | tail -45`
Expected: FAIL with a large count. Write the total into the commit message. Every later task must lower it. Task 12 requires `verify-open: clean`.

**Step 4: Commit (user runs it)**

```bash
git add scripts/verify-open.sh Makefile
git commit -m "build: add verify-open to track closed inputs" \
  -m "Baseline: <N> references. The target fails until the cleanup tasks finish." \
  -m "Co-Authored-By: Claude Sonnet 5.5 <noreply@anthropic.com>"
```

---

## Task 5: Remove TQE and TCS

**Step 1: Delete the products**

```bash
git rm -rq operators/tqe operators/tcs cmd/tqe-manager cmd/tcs-manager \
  charts/tqe-operator charts/tcs-operator charts/tarantool-queue charts/tarantool-columnstore \
  test/matrix/tqe test/matrix/tcs test/e2e/tqe_pipeline_test.go test/e2e/tcs_pipeline_test.go
git rm -q config/crd/bases/queue.dataplatform.vk.team_* config/crd/bases/columnstore.dataplatform.vk.team_*
```

**Step 2: Fix the build files**

- `Makefile`: delete the `operators/tqe`, `operators/tcs` lines in `generate`, the `tqe`/`tcs` copies in `charts-sync-crd`, the `tqe-operator`, `tcs-operator`, `tarantool-queue`, `tarantool-columnstore` entries in `charts-deps`, `charts-pack-*`, `charts-lint-ci`, and the `tqe-manager`/`tcs-manager` build lines.
- `Dockerfile`: delete the `tqe-manager` and `tcs-manager` build and `COPY` lines. Task 9 replaces the whole file.
- `.go-arch-lint.yml`: delete the `tqe` and `tcs` components and their `deps`.
- `scripts/`: delete anything that mentions `tqe` or `tcs` (`grep -l -i -E 'tqe|tcs' scripts/*`).
- `test/matrix`: delete `tqe` and `tcs` from the package list in the README and the `e2e-matrix` target.

**Step 3: Build, test, count**

```bash
go build ./... && go vet ./... && go test ./... -count=1 2>&1 | tail -20
grep -rIn -i -E 'tqe|tcs|queue\.dataplatform|columnstore' --exclude-dir=.git --exclude-dir=plans . | head -20
make verify-open 2>&1 | tail -3
```

Expected: build and tests pass. The grep should show only comments and docs. Fix those. `verify-open` count is lower than the baseline.

**Step 4: Commit (user runs it)**

`git add -A && git commit -m "refactor: remove TQE and TCS products" ...` with the trailer.

---

## Task 6: Remove the edition layer, centralized delivery, go-discovery and TCM

This is the riskiest task. Work in small compile-driven steps and commit after each group.

**Group A: TCM**

Files to delete or edit: `pkg/sdk/workload` TCM pod and Service code, `pkg/sdk/config/render.go` (`RenderTCMYAML*`, `buildTCMDoc`), `reconcileTCMConfigSecret` in `pkg/sdk/config/publish.go`, `ReconcileTCM` in `reconcile_cluster.go`, the TCM types in `pkg/sdk/types`, the `tcm` spec field in `operators/tdb/api/v1alpha1`, the `tcm` values in the chart.

Find them: `grep -rIln -i -E '\btcm\b' --include=*.go pkg operators cmd | grep -v _test`
Delete the code, then the tests that fail to compile, then run `make generate`.

**Group B: edition layer**

- Delete `pkg/sdk/edition` (including `ee/`).
- In `internal/operator/manager/manager.go` delete the `--edition` flag, `TDB_EDITION`, `resolveEdition`, and the `edition.Registry` wiring. Controllers that take `Edition: reg` lose that field.
- Delete `cmd/manager-ce` and `cmd/manager-ee`. `cmd/manager` is the only entry point.
- Webhooks: `ValidateConfigStorage(ed, ...)` becomes a CE rule inline: only `file` is valid.

**Group C: centralized delivery and discovery**

- Delete `pkg/sdk/config/delivery/centralized`, `pkg/sdk/config/publish_etcd.go`, `pkg/sdk/discovery`, the `EEHooks` usage in `operators/tt/controller` (drift, watches).
- In `pkg/sdk/api/common/v1alpha1/rfc_types.go` remove `EtcdConfigStorageSpec`, `TarantoolConfigStorageSpec`, the integrity fields. `ConfigStorageSpec` keeps `file` only.
- Delete the etcd workload code (`pkg/sdk/workload/etcd.go`, etcd image and PVC settings).
- Run `go mod tidy`. Expected: `go-storage`, `go-discovery` and their dependencies disappear from `go.mod`. If one stays, find the importer with `go mod why -m <module>`.

**Gate after each group**

```bash
go build ./... && go vet ./... && go test ./... -count=1 2>&1 | tail -20
grep -rIn -i -E 'etcd|centralized|go-discovery|go-storage|integrity|edition' --include=*.go pkg operators cmd internal | grep -v _test | head -30
make verify-open 2>&1 | tail -3
```

Expected: build and tests pass, the grep list shrinks to zero for the removed concepts (the `etcd` word may stay in a comment about vshard or in the discover Job, review each hit), the `verify-open` count falls.

**Commit (user runs it)** after each group:
`refactor: remove TCM`, `refactor: remove edition layer`, `refactor: remove centralized config delivery`.

---

## Task 7: Verify iproto TLS (result: TLS stays)

Done on 2026-12-02. No repository change.

The experiment ran `docker.io/tarantool/tarantool:3.9` (`Tarantool 3.9.0`, Community build) with a config whose
`iproto.listen` entry had `params: {transport: ssl, ssl_cert_file, ssl_key_file}` and a self-signed certificate.
The instance started and kept running. `openssl s_client -connect` completed a handshake (TLSv1.2,
`ECDHE-RSA-AES256-GCM-SHA384`, peer `CN=localhost`).

So iproto TLS works on CE and the operator keeps the feature (`spec.tls`, the managed certificate Secret, `TLSEnabled`
and friends). The plan said to stop here in that case.

Related checks on the same image: `config.etcd` and the `TT_CONFIG_ETCD_*` variables are rejected as Enterprise only,
`election` failover works, `box.backup.start` exists. See "Facts verified on CE 3.9.0" in the design doc.

Follow-ups created by this result:

- Task 10: add a TLS case to the real-cluster e2e. Install a cluster with `tls.enabled: true` and a BYO certificate
  Secret, then connect through the router with TLS.
- Task 12: `docs/ADR_CE_ONLY.md` must not claim TLS is removed. It does not.

---

## Task 8: Rename kinds and fold the charts

**Step 1: Check for identifier conflicts**

```bash
grep -rIoh -E '\bTarantool(Cluster|Storage|Routers|Backup|Restore)[A-Za-z]*' --include=*.go . | sort -u
```

Expected: no output. Any hit is a conflict to resolve first.

**Step 2: Rename Go identifiers, CRD kinds and plurals**

```bash
files=$(grep -rIlE 'Tdb(Cluster|Storage|Routers|Backup|Restore)|tdb(cluster|storage|router|backup|restore)' --exclude-dir=.git --exclude-dir=plans .)
echo "$files" | xargs sed -i -E \
  -e 's/\bTdb(Cluster|Storage|Routers|Backup|Restore)/Tarantool\1/g' \
  -e 's/\btdb(clusters|storages|routers|backups|restores)\b/tarantool\1/g'
for f in config/crd/bases/*tdb*; do mv "$f" "${f//tdb/tarantool}"; done
make generate && go build ./... && go test ./... -count=1 2>&1 | tail -20
```

Expected: build and tests pass. Review `git diff --stat` for surprises, for example short names (`tdb`) in `kubebuilder` markers: `grep -rn 'shortName' operators`. Set short names to `tnt` or similar by hand.

**Step 3: Fold the library subcharts**

Create `charts/tarantool-operator` from `charts/tdb-operator` plus the templates of `charts/tarantool-base-operator` (copy `templates/_*.tpl`, merge `_helpers.tpl`, keep the `{{- define "tarantool-operator.xxx" }}` names consistent). Create `charts/tarantool-cluster` from `charts/tarantooldb` plus `charts/tarantool-base-app`. Then:

```bash
git rm -rq charts/tdb-operator charts/tarantooldb charts/tarantool-sample charts/tarantool-base-operator charts/tarantool-base-app
```

Remove `Chart.lock`, `dependencies:` and all `*.tgz`. Delete the `charts-deps`, `charts-pack-*` make targets and the `ensure-helm` helper dependency step. Update `charts-sync-crd` to the new chart paths.

**Step 4: Chart fixes found while running tdb-operator**

- `storage.persistence.storageClassName` and its WAL variant: document that the operator never assumes a default StorageClass, and fail rendering with a clear message when empty and `pvcStorageClassRequired` is true (default true).
- Remove all `replicasets`/`instances` from `examples/*.yaml`. The operator owns the topology (pods are `routers-001-0`, `storages-001-0`).
- Remove the `app.vshard_bootstrapper` module from the default `routers` group.
- Defaults: `image.repository: tarantool/tarantool`, `jobsImage` empty (set in Task 9).

**Step 5: Gate**

```bash
helm lint charts/tarantool-operator charts/tarantool-cluster
helm template smoke charts/tarantool-operator -n tarantool-system | grep -c 'kind: CustomResourceDefinition'
helm template smoke charts/tarantool-cluster -n demo --set storage.persistence.storageClassName=local-path | grep -E '^kind: Tarantool'
```

Expected: lint clean, 7 CRDs (cluster, storage, routers, backup, restore, TtCluster, TtReplicaset), and the three `TarantoolCluster`, `TarantoolStorage`, `TarantoolRouters` documents.

**Commit (user runs it)**: `refactor: rename kinds to Tarantool*`, then `refactor(charts): fold library subcharts`.

---

## Task 9: Public images

**Files:**
- Create: `build/Dockerfile` (operator + instance manager)
- Create: `build/Dockerfile.jobs` (tt + rclone + kubectl)
- Create: `build/Dockerfile.tarantool` (reference operand)
- Delete: `Dockerfile`, `.dockerignore` entries that name corp paths

**Step 1: Operator image**

```dockerfile
FROM golang:1.26 AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/manager ./cmd/manager \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/im ./cmd/instance-manager

FROM gcr.io/distroless/static:nonroot
COPY --from=builder /out/manager /manager
COPY --from=builder /out/im /im
USER 65532:65532
ENTRYPOINT ["/manager"]
```

Rename the binary `/tdb-im` to `/im` everywhere: `grep -rn 'tdb-im' --exclude-dir=.git --exclude-dir=plans .`. Remove the `run-manager` symlink and update the chart `command`.

Build and check: `podman build -f build/Dockerfile -t tarantool-operator:dev .`
Expected: success. The init container that copies the instance manager must still find it (`pkg/sdk/workload/instance_manager.go`).

**Step 2: Jobs image**

Build from `alpine`, install `kubectl` and `rclone` from their official release archives, and `tt` from the tarantool/tt release archive. Pin each version and verify the SHA256 sums in the Dockerfile. Check what the Jobs run: `grep -rIn -E '"(tt|rclone|kubectl)' --include=*.go pkg | grep -v _test`.

Verify: `podman run --rm tarantool-operator-jobs:dev sh -c 'tt version && rclone version && kubectl version --client'`
Expected: three versions.

**Step 3: Reference operand image**

`FROM tarantool/tarantool:3.9`, add `vshard`, `crud` and `metrics` rocks, and a minimal app that defines the router and storage roles the example values use. First find how rocks install in that image: `podman run --rm tarantool/tarantool:3.9 sh -c 'which tt tarantoolctl; ls /usr/local/bin'`, then use `tt rocks` or `tarantoolctl rocks install vshard`. Record the working command in the Dockerfile comment.

Verify: start it with podman and call `require('vshard')`, `require('crud')`, `require('metrics')` through `tarantool -e`.

**Step 4: Point defaults at the new images**

Chart values: operator image `tarantool-operator`, jobs image `tarantool-operator-jobs`, operand `tarantool/tarantool`. Registry prefixes are empty by default so users set `imageRegistry`.

**Commit (user runs it)**: `build: public Dockerfiles for operator, jobs and reference operand`.

---

## Task 10: Real-cluster e2e on kind or k3s with podman

**Files:**
- Create: `test/e2e/cluster.sh`
- Modify: `Makefile` (`e2e-kind` target)

**Step 1: Write the script**

Steps the script performs, each with a failing exit on error:

1. Create or reuse the cluster (`KIND_EXPERIMENTAL_PROVIDER=podman kind create cluster --name tarantool-e2e`, or reuse the current k3s context when `USE_CURRENT_CONTEXT=1`).
2. Build the three images, `podman save` each and import (`kind load image-archive`, or `sudo k3s ctr images import -`). Verify the import with a listing before installing. A missing image is the failure mode we hit before (`ImagePullBackOff` with `403`).
3. `helm upgrade --install` the operator, then the cluster chart with `storage.persistence.storageClassName` set.
4. `kubectl wait --for=condition=Ready tarantoolcluster/demo --timeout=10m`.
5. Check the bootstrap: `box.space._bucket:count()` on the storage master through a router call is greater than zero. This proves the config and bootstrap phase ran.
6. Write and read one tuple through the router with `crud`.
7. Kill the storage pod and wait for Ready again.
8. Uninstall and delete the namespaces.

**Step 2: Run it**

Run: `make e2e-kind`
Expected: exits 0 and prints each step. If step 5 reports zero buckets, the pipeline fix did not reach the real wiring. Debug with `kubectl -n tarantool-system logs deploy/tarantool-operator`.

**Commit (user runs it)**: `test: add real-cluster e2e`.

---

## Task 11: CI, docs, license

**Step 1: GitHub Actions**

Create `.github/workflows/ci.yml` with jobs: `unit` (`go vet`, `go test -race ./...`), `lint` (golangci-lint, `make archlint`, `make verify-crd`), `charts` (`helm lint`, `helm template`), `verify-open` (`make verify-open`), `e2e` (kind with podman, `make e2e-kind`, on pushes to main only).

**Step 2: English docs**

Replace `README.md` with an English version: what it is, CE-only scope, the CRDs, the pipeline phases (reuse the Mermaid diagrams), install steps, uninstall. Translate or drop each file under `docs/` (Russian). Derive `docs/quickstart.md` from `$SRC/demo.md` and keep only the CE parts: kubeconfig, image import, operator install, cluster install with `storageClassName`, watching, connecting, scenarios, cleanup, troubleshooting rows that still apply.

**Step 3: License (blocked on the user)**

Do not add a `LICENSE` file until the user confirms two things: the license (Tarantool itself uses BSD-2-Clause) and the right to open this code. Leave a `TODO` line in the README.

**Commit (user runs it)**: `ci: add GitHub Actions` and `docs: English README and quickstart`.

---

## Task 12: Final verification

**Step 1: Zero closed references**

Run: `make verify-open`
Expected: `verify-open: clean` and a successful `GOPRIVATE= GOFLAGS=-mod=readonly go build ./...`.

**Step 2: Full checks**

Run: `make check` (generate, vet, test, race, lint, archlint, verify-crd) and `make e2e-kind`.
Expected: all green.

**Step 3: Clean-room build**

```bash
rm -rf /tmp/to-clone && git clone . /tmp/to-clone && cd /tmp/to-clone
GOFLAGS=-mod=readonly GOPROXY=https://proxy.golang.org GOSUMDB=sum.golang.org go build ./...
podman build -f build/Dockerfile -t tarantool-operator:clean .
```

Expected: both succeed from a fresh clone with only public inputs.

**Step 4: Review**

Use @superpowers:requesting-code-review on the whole branch. Pay attention to: leftover `etcd` and `edition` words in comments, status reasons that mention removed features, the failure catalog entries for TCM and etcd, webhook configuration names, and metric names that contain the old product name.

---

## Risks to watch during execution

- Task 6 can expose coupling between SDK packages. Use `go-arch-lint` and `go mod why` before deleting more than one package at a time.
- Task 3 turns on the recovery gates for the multi-CR path for the first time. Treat a new failing test in `operators/tt` as information.
- Task 9 Step 3 depends on how the official image installs rocks. Resolve this before Task 10.
- The license and the right to publish are decisions outside the code. They block the first public push, not development.

---

## Amendments found during execution

Collected from the reviews of Tasks 1 to 5. Each item names the task that should absorb it.

- Task 8: also rename the directory `operators/tdb` and the chart paths `charts/tdb-operator` and `charts/tarantooldb`. The rename step covers Go identifiers and CRD kinds only.
- Before Task 8: decide the new default application name. `AppNameVal` in `pkg/sdk/platform/scheme.go`, `DefaultEtcdPrefix` in `pkg/sdk/config/render.go`, `DefaultImage` in `pkg/sdk/workload/reconcile.go`, and the chart and image names still carry `tarantooldb`. `verify-open` cannot reach zero until this is decided.
- Task 6: fix `test/matrix/harness/setup.go:344`. `skipChartCRDs :=` is declared at line 238 and again at 344 in the same function, so `go vet -tags matrix ./test/matrix/...` fails. The defect exists in the source tree too. Change the second `:=` to `=` or drop the duplicate, then confirm the matrix packages compile.
- Task 6: `productID` in `operators/tt/controller/merge_wiring.go` now loops over a one-element slice and falls back to the same annotation. Replace the body with a direct `strings.TrimSpace(cluster.Annotations[annProductTDB])` while the product wiring is being simplified. Also remove the blank line that detaches the `ManagedProduct` doc comment in `wiring.go`.
- Task 6, optional: add a `go-arch-lint` rule that `pkg/sdk` imports no product package. The deleted `verify-product-imports.sh` did not enforce it, and nothing in the repo enforces it today.
- Task 8: `charts-pack-base-operator` now copies nowhere. The folding of the library subcharts removes it.
- Task 11: reword the leftover TQE and TCS flavored examples in `README.md:48`, `pkg/sdk/ARCHITECTURE.md:33`, `pkg/sdk/pipeline/pipeline.go:29` and `pkg/sdk/pipeline/README.md:13` ("gRPC, scheduler"). Also fix the references to files that do not exist: `docs/STAND.md`, `docs/SDK_SPEC.md`, `docs/TROUBLESHOOTING.md`.
- Task 11: `mutatePath` equals `validatePath` in `charts/tdb-operator/values.yaml`. This is inherited. Add a note if a mutating webhook is ever registered.
- Task 12: the `verify-open` patterns are case-sensitive and `\b` does not split at underscores. Add `-i` and tighten the word boundaries after TCM is removed.

### Added after Task 6 group B

- Task 6 group C: delete `pkg/sdk/config/drift.go` (`ConditionConfigDrift`, `CheckConfigDrift`). Nothing calls them since the EE hooks went away.
- Task 6 group C: fix or drop the stale comment about `manager-ce` and `manager-ee` at the top of `pkg/sdk/config/delivery/centralized/client.go`. The package itself is deleted in this group.
- Task 6 group C: `pipeline.Capabilities.Observer` is read nowhere, and it was not read before the edition layer was removed. The static observer is wired but inert. Decide whether to remove `Capabilities`, the `Caps` fields on `ClusterPipelineRunner` and `TtClusterReconciler`, and the `pkg/sdk/runtime/observe` packages if nothing else uses them. Check `git grep -n 'runtime/observe'` first.
- Cleanup: `TtClusterReconciler.SetupWithManager(ctx, ...)` no longer uses `ctx`. Rename it to `_` if the signature is not shared.
- Optional: add webhook tests for the tarantool and integrity rejections. The rule-level tests already cover them.

### Added after Task 6 group C1

Task 6 is split in two commits for group C. C1 removed the config delivery layer. C2 removes the etcd workloads. These follow-ups come from the C1 review.

- C2: `Plat.ConfigStorage`, `Topology.ConfigStorageCount`, `topology.ConfigStorageCount`, `ReconcileConfigStorage`, `workload/config_storage.go` and `ReconcileEtcd` are reachable but do nothing since nothing sets the counts. Delete them with the etcd workloads. `topologyFingerprint` still includes `etcd=N`. Drop it. `EtcdImage`, `EtcdPersistence`, `platform.AnnEtcdImage`, `DefaultEtcdPrefix` and the `Plat.Etcd` fields go with the etcd workloads.
- C2: `ReconcileConfigPublish` returns `(bool, error)` and the bool is always false. Change the signature to `error`. Drop the `pubInProgress` branch in `pkg/sdk/pipeline/config.go` and the `export.go` facade. Remove the redundant `publishMode(h) == PublishModeFile` check in `publish.go`.
- C2: remove the unset `PublishTarget` fields (`Managed`, `Endpoints`, `CredentialsSecret`, `TLSSecret`, `IntegrityEnabled`, `IntegritySigningSecret`) and the stale `// file | etcd | tarantool` comment in `pkg/sdk/types/types.go`.
- C2: the legacy `ensureRouterPod` and `createStoragePod` paths in `pkg/sdk/workload` are reachable only from tests, because the binary wires `ClusterEnsurer`. Check with `go run golang.org/x/tools/cmd/deadcode@latest ./cmd/manager` and delete them with their tests if nothing else needs them.
- Optional: move `pkg/sdk/config/goconf/parity_tt_cluster_test.go` into a nested module such as `test/parity/go.mod`. That removes `tt/lib/cluster`, `etcd/client/v3` and `etcd/tests/v3` from the root `go.mod`. The test is the only independent check of the generated cluster YAML against the upstream Tarantool schema, so keep the test.

### Added after Task 6 group C2

- New task before Task 8, "dead-path sweep": the binary wires `workload.ClusterEnsurer`, so the legacy single-CR pod builders are reachable only from tests. They are `Reconciler.ReconcileAll`, `ReconcileStorage`, `ReconcileRouter`, `ensureRouterPod` and `createStoragePod`. `TestReconcile_Integration_MinimalCluster` and other integration tests use them. Move those tests to the multi-CR path (`ClusterEnsurer` plus the replicaset controller), then delete the legacy builders and the tests that only covered them. Run `deadcode ./cmd/manager` (production) and `deadcode -test ./...` and delete what only tests reach.
- Same sweep, from the C2 review: functions that only tests call. In `workload`: `annotateFingerprint`, `AnnotateWorkloadsApplied`, `PodServiceFQDN` (three copies), `ApplyPVCRetentionOnDelete`, `EnsureFinalizer`, `HandleDelete`, `ResolveImage`, `WorkloadsApplied`, `WorkloadsUnchanged`. In `config`: `BuildDocumentMap`, `ParseConfigYAML`, `bootstrapLeaderInstance`, `CollectComputed`, `SetKnobPath`, `ExtraUserCredBindings`, `RenderConfigYAML`, `RenderConfigYAMLWithHooks`, `hierarchyCollectorSources`, `ValidateConfigHierarchy*`. Elsewhere: `instance.SyncObservedRoles`, `lifecycle.RebalanceRouterHook` and `SetRebalanceRouterHook`, `lifecycle.ReplicationUpstreamEval`, `metrics.Observe*` and `SetClusterPhase`, `jobs.Observe`, `iproto.Client.BoxHealthy`, `iproto.PodTLSFromMount`, `adapt.PodExtras`, `k8scheck.SplitFix`, and the `controller/reasons.go` helpers `failMessage`, `fixFor`, `withFix`. Check each before deleting. Some may be worth wiring up instead (for example the metrics).
- Dead even with tests: `placementFrom`, `tlsEnabled`, `ListClusterReplicasets`, `OptionalGet`, `ListByClusterName`, `ResolveSecretKey`, `Snapshot.Describe`.

### Production gaps found by the dead-path sweep

The sweep compared what the docs promise with what the binary wires. These are real gaps, not cleanup. Each becomes a task with a failing test first. Fix them before the legacy path is deleted, because the legacy path is the only code that ever implemented some of them.

- Gap A, data loss (fixed): `pvcRetention: retain` is documented as the default and is not applied. `Plat.PVCRetention` is parsed and never read. PVCs get a controller owner reference to the `TtReplicaset` (`pkg/sdk/workload/replicaset.go`, `ensureReplicasetSizedPVC`), so deleting the cluster garbage-collects the volumes. Wire `ApplyPVCRetentionOnDelete` and `HandleDelete` (kept in `pkg/sdk/workload/lifecycle.go`) into the delete path. For `retain`, strip the owner references from the PVCs before the TtReplicaset goes away.
- Gap B, scale-down (fixed, storage only; routers always scale down; the `allow-scale-down` annotation now reaches the gate through `ApplyLifecycleAnnotations`; the `ScaleDownBlocked` status reason is still unused and belongs to Gap D): lowering `replicas` inside one replicaset deletes the surplus pods without checking the scale-down policy (`deleteReplicasetOrphans`). Removing a whole replicaset is gated in `operators/tt/multicr/group_reconciler.go`. The legacy `deleteOrphansByRole` honored `Forbid` and `Force`. Add the gate to `deleteReplicasetOrphans` and make `Forbid` the default.
- Gap C (fixed, wired through TdbCluster, TtCluster and TtReplicaset; TdbBackup and TdbRestore are not paused), pause annotation: `reconciliationLoop=disabled` is documented (README, OPERATOR.md, COOKBOOK, USE_CASES, chart values) and `test/matrix/tdb/matrix_test.go` expects phase `ReconcilePaused`. No controller checks `IsReconciliationDisabled`. Wire it: copy the annotation to the TtCluster in `ensureTtCluster`, return early after `clusterManagedBy` in `ttcluster_controller.go` with a status patch, and check it in `TdbClusterReconciler.Reconcile`. Mind the arch-lint layering: the tt operator cannot import `tdbv1alpha1`. About 3 to 4 files and 30 to 60 lines.
- Gap D (fixed: `pkg/sdk/failure`, `Failure` on TtCluster and TdbCluster status, cleared on progress, ready, pending and pause; the old tdb catalog and its unused reasons are deleted; no step passes `ObjectRef` yet, so `objectKind` and `objectName` stay empty), `status.failure`: documented as `{reason, message, fix, objectKind, objectName}` and not implemented. No status struct has a `Failure` field. The catalog helpers `fixFor`, `failMessage`, `withFix` and `SplitFix` in `operators/tdb/controller/reasons.go` are unused. Add a `FailureStatus` type to the common API, add `Failure *FailureStatus` to the cluster statuses, move the catalog to a package that the tt controller can import, and fill it in `pipelineStatusSink.SetFailed` (use the `refs` argument for object kind and name, clear it in `SetReady`), then regenerate the CRDs. About 6 to 8 files and 80 to 150 lines.
- Gap E (fixed, `rolePodTemplate` renders the extras, `make charts-lint-ci` checks them), chart pod extras: the values `storage.initContainers`, `containers`, `volumes`, `volumeMounts` and `env` (and the router equivalents) are listed in `charts/tarantooldb/values.yaml` but silently ignored. `_multicr.tpl` includes only `rolePodTemplate`, which renders placement and resources. The helpers `tarantool-base-app.podTemplate` and `podExtras` that render the extras are defined and never included. Merge the extras into `rolePodTemplate` and add a test that proves an init container and an extra volume reach a pod through the TtReplicaset `podTemplate` overlay. The sweep step that removes `PodExtrasSpec` and `_podextras.tpl` follows this fix.
- Gap F, metrics: `metrics.ObserveReconcile`, `ObserveOperation`, `SetClusterPhase`, `ObservePrimaryFlip` and `jobs.Observe` are never called, so most operator metrics are empty. Wire them into the controllers and the pipeline sink (decided: wire, not delete). Check which metric names `charts/*/templates` and docs promise.
- Gap G (fixed: rolls are gated on the readiness of the other pods of the replicaset, and the per-reconcile budget no longer matters because each reconcile starts empty): the delete budget is per replicaset and not per cluster. `Reconciler.MaxPodDeletesPerReconcile` is set nowhere in production. `ShardTemplateLabels` and `ShardTemplateAnnots` are ignored. Existing pods never get their annotations or workloads fingerprint re-stamped. A changed image is not a recreate trigger. Review each and either fix or document.
- Test coverage gap behind all of this: `pkg/sdk/workload/replicaset.go` has 0% coverage and `operators/tt/controller` has no test files. Write `pkg/sdk/workload/replicaset_test.go` (about 20 tests, 400 lines) before deleting the legacy path. The behaviors to cover are listed in the sweep analysis: env, volumes and mounts, PVC class and size with the WAL fallback, lost PVC refusal, probes, resources, security context, scheduling, preStop, platform pod annotations, headless Services, label sync, recreate on spec change with the delete budget, orphan handling with the scale-down gate, TLS and trust error paths.
- Decisions taken: the fingerprint skip optimization is dropped (it was never active, and `ReconcileAll` now runs cluster-wide objects only). The observed-role sync is deleted. Metrics are wired. The pod extras Go bridge is deleted.

### Findings from writing the replicaset tests

`pkg/sdk/workload/replicaset_test.go` and `replicaset_pod_test.go` (42 tests, `replicaset.go` coverage 0% to 91 to 100%) pin the current behavior of the multi-CR pod builder. Mutation checks confirmed that dropping each of 21 behaviors fails a test. The work also exposed these defects. They are not pinned by tests. Each gets a failing test together with its fix.

Fix first, because they change what a user can do or lose:

- Gap H (fixed), overlay breaks reconcile: `MergePodTemplateSpec` (`pkg/sdk/workload/podtemplate_merge.go`) marshals `containers` as `null` when the overlay has none. The strategic merge then deletes the base containers and the reconcile fails with `no containers`. Any `podTemplate` that sets only nodeSelector, tolerations, volumes, initContainers or metadata fails every reconcile. The emptiness check at the top also ignores `ServiceAccountName` and `PriorityClassName`, so an overlay with only those is silently dropped. Fix the merge to keep the base containers when the overlay has none. This must land before Gap E.
- Gap I (fixed), foreign pod deletion: `lookupAppPod` (`pkg/sdk/workload/recreate.go`) fetches a pod by name only. A pod named like one of ours but owned by someone else gets deleted and replaced. Check owner and labels before deleting.
- Gap J (fixed), recreate noise: when a stale pod has a deletion timestamp, the slow path deletes it again and then fails with `AlreadyExists` on the create in the same reconcile. Skip terminating pods in `ensureReplicasetPod` and requeue. The recreate tests assert a delete plus a new pod in one pass. Update them to two passes when this lands.

Then, in order of impact:

- Gap K, image and drift (fixed for secrets, delivery mode and re-stamping, see below): `appPodRecreateReason` has no image check, so a changed image rolls pods only through the upgrade manager in the post-config phase. Confirm that with the real-cluster e2e. While the pod fingerprint annotation matches, hostname, subdomain and central-config env drift are not checked. `h.Config.Publish.Mode` and credential env are not in `WorkloadsFingerprint`. `syncInstanceWorkloadsFP` is unused on this path, so after a fingerprint change every pod takes the slow path on every reconcile.
- Overlay precedence: `replicaset.go` lines about 290 to 299 overwrite the overlay's `securityContext` with the operator's fsGroup-only context, and platform placement replaces the overlay's nodeSelector, tolerations and affinity. Overlay changes are not part of the fingerprint or the recreate reasons, so existing pods never roll when the overlay changes. Decide the precedence, document it, and add the overlay to the fingerprint.
- `TLS.Enabled` is ignored: the server TLS Secret is mounted whenever it exists. A missing managed Secret is silently skipped even when TLS is enabled. Only a missing bring-your-own Secret errors. Decide the intended behavior and make `Enabled` authoritative.
- WAL fallbacks are asymmetric: the WAL class falls back through the replicaset data class before the cluster WAL class, and the WAL size never falls back to the replicaset data size. Decide the intended order and test it.
- Smaller: `rw.Role == ""` is treated as storage for PVCs and env but labels get an empty role. `LabelReplica` is the ordinal on pods and the pod name on PVCs. Client errors from list, get and create are returned without context. A PVC failure on a later ordinal leaves earlier pods and the Service already created. Orphans are listed by shard label only (safe because of the owner check). `ShardTemplateLabels` and `ShardTemplateAnnots` are not applied. `OverlayErrorBlocksPod` skips itself when the merge accepts duplicate container names, replace it with a deterministic case.

Gap K outcome. The image check stays out of the workload layer on purpose: `UpgradeManager` rolls images with quorum and primary gates, and a recreate reason would bypass them. Fixed: the server TLS Secret name and the credentials Secret name and key now roll pods when they change, delivery mode is part of the fingerprint, and a pod that needs no recreate is re-stamped so the fast path resumes. Still open: the overlay precedence item and the others below.

Smaller items outcome. Fixed: `TLS.Enabled` is authoritative (disabled never mounts, enabled with a missing managed Secret errors with a fix hint, disabling rolls pods that still mount the Secret), WAL size and class resolve replicaset WAL, cluster WAL, replicaset data, cluster data, an empty role means storage everywhere, and replicaset errors name the replicaset and pod. Known limit: enabling TLS on a running cluster does not roll pods that lack the volume, because deleting them before the Secret exists would leave no way to recreate them. Overlay precedence is fixed: defaults go in first, the overlay merges on top, and a podTemplateHash annotation rolls pods when the overlay or placement changes. Still open: `ShardTemplateLabels` and `ShardTemplateAnnots`, partial-create ordering, `OverlayErrorBlocksPod`.

Sweep outcome. Deleted the legacy single-CR pod builders (`ReconcileAll` on the Reconciler, `ReconcileStorage`, `ReconcileRouter`, `ensureRouterPod`, `createStoragePod` and their helpers), the unused surplus-pod helpers, `ShardTemplateLabels` and `ShardTemplateAnnots`, `EnsureFinalizer`, `HandleDelete`, `jobs.Observe`, `k8scheck.Object`, three unused tt script helpers, `ReconcileFinalizer`, `PodExtrasSpec` and `_podextras.tpl`. The 14 tests that covered live cluster-wide code through the legacy entry point moved to `cluster_ensurer_test.go`. `deadcode ./cmd/...` now reports only `failure.Reasons`, which the catalog test uses. `workload` coverage stays at 91.7 percent.

Findings from the first real-cluster run (k3s, Task 10). Each one is fixed with a test: the vshard bootstrap connected to a legacy Service name (`demo-router`) and never reached the router, silently, while the cluster reported Ready. Once the bootstrap annotation was set, `replication.autoexpel` rendered as a list, which the Tarantool 3 schema rejects, so every later reconcile failed. Config replicaset and instance names declared by the user did not match the pod names and crash-looped the pods. A WAL volume was created although `wal.enabled` was false. The chart accepted an empty `storageClassName` and the operator then refused the PVC. Backup member names, the restore-creds pod and the Job router URI still used the legacy single-CR names. Still open from the run: the `WorkloadFailed` fix hint says to describe a pod or PVC even when the failure is a config schema error, the product hook still emits `roles_cfg` for the closed `roles.metrics-export` role, and the bootstrap swallows connection errors as "in progress" without a log line.

Task 12 outcome. A fresh clone builds, vets and passes `go test -race` with `GOFLAGS=-mod=readonly GOPROXY=off`, every module in `go.mod` is public, and `make verify-open` is clean. `golangci-lint`, `glint` and `go-arch-lint` report nothing. Open before a release: `govulncheck` reports 18 findings that need dependency and toolchain bumps with network access (the Go standard library fixes land in 1.26.11, and the modules are otel sdk, trace and the otlp exporters, grpc, x/net and klauspost/compress), the Dockerfiles and the two workflows have never run, the license and the API group are placeholders, and TLS, backup, restore, external replication and multi-replica failover have no real-cluster coverage.

Network run. With network access the Dockerfiles were built for real and the end-to-end run passed all five scenarios on images built from them. That found: the rock server returns the git head for an unpinned rock and needs git, unzip and cmake to build it, so the app image now builds pinned released rocks in a toolchain stage. `roles.metrics-export` does not exist in the open metrics rock, so the chart, the examples and the product hook no longer name it. Dependency bumps and Go 1.26.11 clear `govulncheck`.

Backup and restore run. The one-shot backup now works end to end (e2e scenario `backup`). It needed five fixes: the jobs Role lacked `pods/exec`, a failed member Job left `box.backup` running so every later backup failed with "already in progress", the script hid the real `tt connect` error, rclone tried to create the bucket on every upload (403 with write-only credentials, 409 on the stand), and the restore-creds script looked for the console socket outside the image working directory. Restore on a running cluster was broken and is fixed (below). The cause: in the multi-CR model nothing gates the `TtReplicaset` controller while a restore runs, so it recreates the storage pods that the restore deletes, and the restore member Jobs never get the volumes. The fix is a gate that the replicaset controller reads (an annotation on the `TtCluster` set by the restore step) plus an e2e scenario that restores a changed space. A one-shot `TarantoolBackup` also ran again after an operator restart, which should not happen once its status is `Succeeded`.

Restore fix. The status fingerprint was written when the restore started, so the next pass read it as already applied, skipped the member Jobs and ran the credentials step. The restore step now holds the storage with the `restore-in-progress` annotation on the `TtCluster` before it deletes the pods, the storage `TtReplicaset` controller creates no pod while it is set, and it is released when every member Job has succeeded. Covered by unit tests for the manager and the controller and by the `backup` e2e scenario, which restores a changed space. A one-shot `TarantoolBackup` that ran again after an operator restart is fixed: its status now records that this generation finished. Still open: scheduled backups were never run on a cluster, and restores of several shards and create-time restore are unverified.

Order of work after the tests are committed: Gap A (PVC retention) and Gap B (scale-down gate), then H, I and J, then E (chart extras), then C and D (pause annotation, `status.failure`), F (metrics), K and the smaller items. Then the sweep step that deletes the legacy path and its tests.
