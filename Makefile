CONTROLLER_GEN ?= go run sigs.k8s.io/controller-tools/cmd/controller-gen@v0.16.5
GOLANGCI_LINT ?= go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.12.2
GOVULNCHECK ?= go run golang.org/x/vuln/cmd/govulncheck@latest
NILAWAY ?= go run go.uber.org/nilaway/cmd/nilaway@latest
GO_ARCH_LINT ?= go run github.com/fe3dback/go-arch-lint@v1.16.0
GREMLINS ?= gremlins
MUTATION_PKG ?= ./pkg/sdk/config
MUTATION_EFFICACY ?= 55
STRESS_COUNT ?= 100
STRESS_PKGS ?= ./pkg/sdk/config/... ./pkg/sdk/instance/...
# Fuzz defaults (override: make fuzz FUZZ_TIME=5m FUZZ_PKG=./pkg/sdk/config)
FUZZ_PKG ?= ./pkg/sdk/config
FUZZ_FUNC ?= FuzzStableCollectorDigest
FUZZ_TIME ?= 30s
# Pin for CI (go-builder has no glint in PATH). Override: GLINT=glint make glint
GLINT ?= go run github.com/aiseeq/glint/cmd/glint@v1.4.2

.PHONY: images image-operator image-jobs image-app generate test test-race test-stress vet lint lint-paranoid archlint mutation nilaway fuzz vulncheck build-strict glint glint-readability build tidy check check-paranoid e2e-k3s verify-crd verify-open cover charts-sync-crd charts-apply-crd charts-lint charts-lint-ci

tidy:
	go mod tidy

generate:
	$(CONTROLLER_GEN) object paths="./pkg/sdk/api/common/..."
	$(CONTROLLER_GEN) object paths="./operators/tt/api/..."
	$(CONTROLLER_GEN) object paths="./operators/tarantool/api/..."
	$(CONTROLLER_GEN) crd:crdVersions=v1,generateEmbeddedObjectMeta=true paths="./operators/tt/api/..." output:crd:artifacts:config=config/crd/bases
	$(CONTROLLER_GEN) crd:crdVersions=v1,generateEmbeddedObjectMeta=true paths="./operators/tarantool/api/..." output:crd:artifacts:config=config/crd/bases
	$(MAKE) charts-sync-crd
	@echo "NOTE: run make verify-crd after API changes (optional EXTERNAL_CRD=…)."

charts-sync-crd:
	mkdir -p charts/tarantool-operator/files/crds
	cp config/crd/bases/tarantool.example.org_tarantoolclusters.yaml \
		charts/tarantool-operator/files/crds/tarantoolcluster.yaml
	cp config/crd/bases/tarantool.example.org_tarantoolstorages.yaml \
		charts/tarantool-operator/files/crds/tarantoolstorage.yaml
	cp config/crd/bases/tarantool.example.org_tarantoolrouters.yaml \
		charts/tarantool-operator/files/crds/tarantoolrouters.yaml
	cp config/crd/bases/tarantool.example.org_tarantoolbackups.yaml \
		charts/tarantool-operator/files/crds/tarantoolbackup.yaml
	cp config/crd/bases/tarantool.example.org_tarantoolrestores.yaml \
		charts/tarantool-operator/files/crds/tarantoolrestore.yaml
	cp config/crd/bases/tarantool.example.org_ttclusters.yaml \
		charts/tarantool-operator/files/crds/ttcluster.yaml
	cp config/crd/bases/tarantool.example.org_ttreplicasets.yaml \
		charts/tarantool-operator/files/crds/ttreplicaset.yaml

# Out-of-band CRD apply (when crds.install=false). Safe on upgrade; uses SSA.
charts-apply-crd:
	kubectl apply --server-side --force-conflicts \
		-f charts/tarantool-operator/files/crds/

# charts-sync-tdb-cr removed: multi-CR only (no legacy TarantoolDB template).

charts-lint: charts-lint-ci

# CI: charts are self-contained, no helm dependency step.
charts-lint-ci:
	helm lint ./charts/tarantool-operator ./charts/tarantool-cluster
	helm template smoke ./charts/tarantool-cluster -n tarantool-demo --set storage.persistence.storageClassName=standard >/dev/null
	helm template smoke ./charts/tarantool-cluster -n tarantool-demo --set storage.persistence.storageClassName=standard -f ./charts/tarantool-cluster/examples/ce.yaml >/dev/null
	@for f in ./charts/tarantool-cluster/examples/*.yaml; do \
		helm template smoke ./charts/tarantool-cluster -n tarantool-demo --set storage.persistence.storageClassName=standard -f $$f >/dev/null || { echo "ERROR: example $$f does not render" >&2; exit 1; }; done
	@if ! helm template smoke ./charts/tarantool-cluster -n tarantool-demo --set storage.persistence.storageClassName=standard | grep -q 'kind: TarantoolCluster'; then \
		echo "ERROR: chart must render TarantoolCluster" >&2; exit 1; fi
	@out=$$(helm template smoke ./charts/tarantool-cluster -n tarantool-demo --set storage.persistence.storageClassName=standard -f ./charts/tarantool-cluster/ci/pod-extras-values.yaml); \
	for want in 'name: init-perm' 'mountPath: /extra' 'name: FOO' 'name: sidecar' 'disk: ssd'; do \
		echo "$$out" | grep -q "$$want" || { echo "ERROR: pod extras not rendered: $$want" >&2; exit 1; }; done
	@if helm template smoke ./charts/tarantool-cluster -n tarantool-demo --set storage.persistence.storageClassName=standard | grep -q '^    wal:'; then \
		echo "ERROR: a WAL volume is rendered while storage.persistence.wal.enabled is false" >&2; exit 1; fi
	@helm template smoke ./charts/tarantool-cluster -n tarantool-demo --set storage.persistence.storageClassName=standard --set storage.persistence.wal.enabled=true | grep -q '^    wal:' || { echo "ERROR: wal.enabled=true renders no WAL volume" >&2; exit 1; }
	@helm template smoke ./charts/tarantool-cluster -n tarantool-demo --set storage.persistence.storageClassName=standard | grep -q 'pods/exec' || { echo "ERROR: the jobs Role lacks pods/exec, backup member Jobs cannot copy files" >&2; exit 1; }
	helm template smoke ./charts/tarantool-operator -n tarantool-system >/dev/null
	@helm template smoke ./charts/tarantool-operator -n tarantool-system | grep -q 'kind: CustomResourceDefinition'
	@if helm template smoke ./charts/tarantool-operator -n tarantool-system --set crds.install=false | grep -q 'kind: CustomResourceDefinition'; then \
		echo "ERROR: CRD rendered when crds.install=false" >&2; exit 1; fi

verify-crd:
	bash ./scripts/verify-crd.sh

verify-open:
	bash ./scripts/verify-open.sh
	GOPRIVATE= GOFLAGS=-mod=readonly go build ./...

test:
	go test ./... -count=1

# Race detector + checkptr (stdlib nil-pointer checks in tests).
test-race:
	go test -race -count=1 -gcflags=all=-d=checkptr=2 ./...

# Stress flaky/race-prone packages (not full ./... — too slow in CI).
test-stress:
	go test -count=$(STRESS_COUNT) $(STRESS_PKGS)

# Layer boundaries (operators → sdk, sdk ↛ product Kind). See .go-arch-lint.yml and pkg/sdk/ARCHITECTURE.md.
archlint:
	$(GO_ARCH_LINT) check

# Mutation testing efficacy gate (requires: go install github.com/go-gremlins/gremlins/cmd/gremlins@latest).
mutation:
	$(GREMLINS) unleash $(MUTATION_PKG) --config gremlins.yml --threshold-efficacy $(MUTATION_EFFICACY)

lint:
	$(GOLANGCI_LINT) run ./...

# All linters enabled (see .golangci.paranoid.yml). Advisory until debt cleared.
lint-paranoid:
	$(GOLANGCI_LINT) run -c .golangci.paranoid.yml ./...

# Uber NilAway — nil→dereference paths (slow; scoped packages in scripts/nilaway-packages.txt).
nilaway:
	@pkg=$$(grep -v '^\#' scripts/nilaway-packages.txt | grep -v '^$$' | tr '\n' ' '); \
	$(NILAWAY) -exclude-test-files $$pkg

# Native Go fuzzing (Go 1.18+). Corpus stored in testdata/fuzz/Fuzz*/.
fuzz:
	go test $(FUZZ_PKG) -run='^$$' -fuzz=$(FUZZ_FUNC) -fuzztime=$(FUZZ_TIME)

# CVE graph (stdlib + deps).
vulncheck:
	$(GOVULNCHECK) ./...

# Go has no GCC-style -werror: vet + full rebuild (-a) is the strict build gate.
build-strict: vet
	CGO_ENABLED=0 go build -trimpath -a -o bin/manager ./cmd/manager
	CGO_ENABLED=0 go build -trimpath -a -o bin/tarantool-im ./cmd/instance-manager

# Domain coverage bar: ./operators/tarantool/... ./pkg/sdk/... ≥95% (see QUALITY.md).
# Soft-excludes: zz_generated*.go, SetupWithManager / watch wiring (tarantoolcluster_controller.go lines ≥600).
cover:
	@# -coverpkg so leaf packages (network/recovery/meta) exercised via facades count.
	go test ./operators/tarantool/... ./pkg/sdk/... -coverpkg=./operators/tarantool/...,./pkg/sdk/... -coverprofile=coverage.raw -covermode=atomic
	@# Exclude generated deepcopy and manager wiring (module path contains ":" — match by filename regex).
	@python3 -c 'import re; p=re.compile(r"tarantoolcluster_controller\.go:(\d+)"); f=open("coverage.raw"); out=open("coverage.out","w"); \
exec("for i,l in enumerate(f):\n" \
"  if i==0:\n    out.write(l); continue\n" \
"  if \"zz_generated\" in l:\n    continue\n" \
"  m=p.search(l)\n" \
"  if m and int(m.group(1))>=600:\n    continue\n" \
"  out.write(l)\n"); out.close()'
	@go tool cover -func=coverage.out | tee /dev/stderr | awk '/^total:/{pct=$$NF; gsub(/%/,"",pct); if (pct+0 < 95) { print "cover: sdk+tdb total " pct "% < 95%"; exit 1 } else { print "cover: sdk+tdb total " pct "%" }}'

# End-to-end run on a real cluster (k3s). Needs E2E_CONTEXT, see test/e2e/k3s.sh.
#   E2E_CONTEXT=default make e2e-k3s
#   E2E_CONTEXT=default E2E_IMAGES=offline VSHARD_SRC=... METRICS_SRC=... make e2e-k3s
e2e-k3s:
	./test/e2e/k3s.sh

# Container images. CONTAINER_TOOL=podman works too.
CONTAINER_TOOL ?= docker
IMAGE_REGISTRY ?=
IMAGE_TAG ?= dev

images: image-operator image-jobs image-app

image-operator:
	$(CONTAINER_TOOL) build -t $(IMAGE_REGISTRY)tarantool-operator:$(IMAGE_TAG) -f Dockerfile .

image-jobs:
	$(CONTAINER_TOOL) build -t $(IMAGE_REGISTRY)tarantool-jobs:$(IMAGE_TAG) -f Dockerfile.jobs .

image-app:
	$(CONTAINER_TOOL) build -t $(IMAGE_REGISTRY)tarantool-app:$(IMAGE_TAG) -f Dockerfile.tarantool .

vet:
	go vet ./...

# Quality contour: generate → vet → unit tests → race → glint → lint → arch → CRD → vulncheck.
check: generate vet test test-race glint lint archlint verify-crd vulncheck

# Hardcore advisory stack (NOT required for merge yet).
check-paranoid: generate vet test-race lint lint-paranoid nilaway fuzz vulncheck build-strict

# Agent-oriented static analysis (go run — works in CI go-builder).
glint:
	$(GLINT) check ./...

# Advisory readability/DRY/clarity debt (medium+).
glint-readability:
	$(GLINT) check ./... -s medium

build:
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/manager ./cmd/manager
