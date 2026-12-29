package config

import (
	"context"
	"fmt"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	"tarantool-operator/pkg/sdk/cluster"
	"tarantool-operator/pkg/sdk/platform"
	"tarantool-operator/pkg/sdk/workload/meta"
)

const AnnotationConfigPublished = platform.AnnConfigFingerprint

// ReconcileClusterConfig ensures ConfigMap config.yml (placeholders only).
func (r *Reconciler) ReconcileClusterConfig(ctx context.Context, h *cluster.Handle) error {
	cm := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      ConfigMapName(h),
			Namespace: h.Namespace(),
		},
	}
	_, err := createOrUpdateConfigMap(ctx, r, cm, func() error {
		if err := controllerutil.SetControllerReference(h.Object, cm, r.Scheme); err != nil {
			return err
		}
		cm.Labels = meta.BaseLabelsWith(h.Labels, h.Instance(), "config")
		if cm.Data == nil {
			cm.Data = map[string]string{}
		}
		yaml, err := MarshalGoconfYAML(ctx, h, h.Hooks)
		if err != nil {
			return err
		}
		cm.Data["config.yml"] = yaml
		return nil
	})
	return err
}

func createOrUpdateConfigMap(ctx context.Context, r *Reconciler, cm *corev1.ConfigMap, fn func() error) (controllerutil.OperationResult, error) {
	var res controllerutil.OperationResult
	var err error
	for attempt := 0; attempt < 5; attempt++ {
		res, err = controllerutil.CreateOrUpdate(ctx, r.Client, cm, fn)
		if err == nil || !apierrors.IsConflict(err) {
			return res, err
		}
		select {
		case <-ctx.Done():
			return res, ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
	return res, err
}

// ReconcileConfigPublish publishes config via the file Secret.
func (r *Reconciler) ReconcileConfigPublish(ctx context.Context, h *cluster.Handle, _ string) error {
	if err := ValidateConfigYAML(ctx, h); err != nil {
		return err
	}
	fp := ConfigPublishFingerprint(h)
	if fp == "" {
		return fmt.Errorf("config publish fingerprint: empty")
	}
	anns := h.Object.GetAnnotations()
	if anns != nil && anns[AnnotationConfigPublished] == fp {
		return nil
	}

	yaml, err := MarshalGoconfYAML(ctx, h, h.Hooks)
	if err != nil {
		return err
	}
	// publishConfigYAML rejects every mode except file.
	if err := r.publishConfigYAML(ctx, h, []byte(yaml)); err != nil {
		return err
	}
	if err := reloadFileModeConfig(ctx, r.Client, h); err != nil {
		return fmt.Errorf("config reload: %w", err)
	}
	return annotateFingerprint(ctx, r.Client, h, AnnotationConfigPublished, fp)
}
