package spaces

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	batchv1 "k8s.io/api/batch/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tarantoolv1alpha1 "tarantool-operator/operators/tarantool/api/v1alpha1"
	"tarantool-operator/pkg/sdk/cluster"
	"tarantool-operator/pkg/sdk/jobs"
	"tarantool-operator/pkg/sdk/tt"
)

// Manager applies declarative spaces via a one-shot Job (Phase 4).
type Manager struct {
	Client client.Client
	Scheme *runtime.Scheme
}

type Result struct {
	Fingerprint string
	Applied     bool
	InProgress  bool
	JobName     string
	Message     string
}

func Fingerprint(spaces []tarantoolv1alpha1.SpaceSpec) (string, error) {
	if len(spaces) == 0 {
		return "", nil
	}
	b, err := json.Marshal(spaces)
	if err != nil {
		return "", fmt.Errorf("marshal spaces: %w", err)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8]), nil
}

// ReconcileWithHandle applies spaces via Job using the platform handle.
func (m *Manager) ReconcileWithHandle(
	ctx context.Context,
	h *cluster.Handle,
	spaces []tarantoolv1alpha1.SpaceSpec,
	appliedFP, image string,
) (Result, error) {
	fp, err := Fingerprint(spaces)
	if err != nil {
		return Result{}, err
	}
	res := Result{Fingerprint: fp}
	if fp == "" {
		res.Message = "no spaces declared"
		res.Applied = true
		return res, nil
	}
	if appliedFP == fp {
		res.Applied = true
		res.Message = "spaces already applied"
		return res, nil
	}

	jobName := fmt.Sprintf("%s-spaces-%s", h.Object.GetName(), fp[:8])
	res.JobName = jobName
	job := &batchv1.Job{}
	key := types.NamespacedName{Namespace: h.Namespace(), Name: jobName}
	err = m.Client.Get(ctx, key, job)
	if apierrors.IsNotFound(err) {
		payload, err := json.Marshal(spaces)
		if err != nil {
			return res, fmt.Errorf("marshal spaces payload: %w", err)
		}
		j, err := jobs.NewTTJob(h, m.Scheme, jobName, image, "spaces", tt.SpacesScript(string(payload)))
		if err != nil {
			return res, err
		}
		if err := m.Client.Create(ctx, j); err != nil {
			return res, err
		}
		res.InProgress = true
		res.Message = "spaces job created"
		return res, nil
	}
	if err != nil {
		return res, err
	}
	if job.Status.Succeeded > 0 {
		res.Applied = true
		res.Message = "spaces job succeeded"
		return res, nil
	}
	if job.Status.Failed > 0 {
		return res, jobs.Failf(jobName)
	}
	res.InProgress = true
	res.Message = "spaces job running"
	return res, nil
}
