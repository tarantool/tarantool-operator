package extrepl

import (
	"context"
	"fmt"
	"sort"
	"strings"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tarantoolv1alpha1 "tarantool-operator/operators/tarantool/api/v1alpha1"
	"tarantool-operator/operators/tarantool/hooks"
	"tarantool-operator/pkg/sdk/cluster"
	"tarantool-operator/pkg/sdk/jobs"
	"tarantool-operator/pkg/sdk/tt"
)

const jobKind = "ext-replication"

// Manager applies/verifies externalReplication for non-declareOnly strategies.
type Manager struct {
	Client client.Client
	Scheme *runtime.Scheme
}

// Result is the reconcile outcome for external replication.
type Result struct {
	Ready       bool
	InProgress  bool
	JobName     string
	Message     string
	Fingerprint string
}

// ReconcileWithHandle applies external replication via Job using the platform handle.
func (m *Manager) ReconcileWithHandle(
	ctx context.Context,
	h *cluster.Handle,
	er *tarantoolv1alpha1.ExternalReplicationSpec,
	annotations map[string]string,
	image string,
) (Result, error) {
	res := Result{}
	if er == nil || !er.Enabled {
		res.Message = "externalReplication disabled"
		return res, nil
	}
	if !tarantoolv1alpha1.ExtReplHasPeers(er) {
		res.Message = "no endpoints"
		return res, nil
	}
	strategy := tarantoolv1alpha1.ExtReplStrategyResolved(er)
	fp := hooks.ExtReplFingerprintFromSpec(er)
	res.Fingerprint = fp

	if strategy == tarantoolv1alpha1.ExtReplStrategyDeclareOnly {
		res.Ready = true
		res.Message = "declareOnly: peers recorded"
		return res, nil
	}

	if annotations != nil && annotations[tarantoolv1alpha1.AnnotationExtReplDone] == fp {
		res.Ready = true
		res.Message = "ext-replication already applied"
		return res, nil
	}

	jobName := fmt.Sprintf("%s-extrepl-%s", h.Object.GetName(), fp)
	if len(jobName) > 63 {
		jobName = jobName[:63]
		jobName = strings.TrimRight(jobName, "-")
	}
	res.JobName = jobName

	job := &batchv1.Job{}
	key := types.NamespacedName{Namespace: h.Namespace(), Name: jobName}
	err := m.Client.Get(ctx, key, job)
	if apierrors.IsNotFound(err) {
		j, err := jobs.NewTTJob(h, m.Scheme, jobName, image, jobKind, tt.ExtReplicationScript())
		if err != nil {
			return res, err
		}
		ct := &j.Spec.Template.Spec.Containers[0]
		ct.Env = append(ct.Env,
			corev1.EnvVar{Name: "ENDPOINTS", Value: strings.Join(collectHostPorts(er), " ")},
			corev1.EnvVar{Name: "STRATEGY", Value: strategy},
			corev1.EnvVar{Name: "MODE", Value: strings.TrimSpace(er.Mode)},
		)
		if err := m.Client.Create(ctx, j); err != nil {
			return res, err
		}
		res.InProgress = true
		res.Message = "ext-replication job created"
		return res, nil
	}
	if err != nil {
		return res, err
	}
	if job.Status.Succeeded > 0 {
		res.Ready = true
		res.Message = "ext-replication job succeeded"
		return res, nil
	}
	if job.Status.Failed > 0 {
		return res, jobs.Failf(jobName)
	}
	res.InProgress = true
	res.Message = "ext-replication job running"
	return res, nil
}

func collectHostPorts(er *tarantoolv1alpha1.ExternalReplicationSpec) []string {
	seen := map[string]struct{}{}
	var out []string
	add := func(raw string) {
		hp := hostPort(raw)
		if hp == "" {
			return
		}
		if _, ok := seen[hp]; ok {
			return
		}
		seen[hp] = struct{}{}
		out = append(out, hp)
	}
	for _, e := range er.Endpoints {
		add(e)
	}
	for _, sh := range er.Shards {
		for _, ep := range sh.Endpoints {
			add(ep.URI)
		}
	}
	sort.Strings(out)
	return out
}

func hostPort(uri string) string {
	uri = strings.TrimSpace(uri)
	if i := strings.LastIndex(uri, "@"); i >= 0 {
		uri = uri[i+1:]
	}
	return uri
}

// AnnotateDoneObject patches AnnotationExtReplDone on any cluster object (TtCluster multi-CR).
func AnnotateDoneObject(ctx context.Context, c client.Client, obj client.Object, fp string) error {
	if obj == nil {
		return nil
	}
	if fp == "" {
		return nil
	}
	baseObj, ok := obj.DeepCopyObject().(client.Object)
	if !ok {
		return fmt.Errorf("extrepl: deep copy is not a client.Object")
	}
	base := baseObj
	ann := obj.GetAnnotations()
	if ann == nil {
		ann = map[string]string{}
	}
	if ann[tarantoolv1alpha1.AnnotationExtReplDone] == fp {
		return nil
	}
	ann[tarantoolv1alpha1.AnnotationExtReplDone] = fp
	obj.SetAnnotations(ann)
	return c.Patch(ctx, obj, client.MergeFrom(base))
}
