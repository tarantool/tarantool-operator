package network

import (
	"context"
	"fmt"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	"tarantool-operator/pkg/sdk/cluster"
	sdktypes "tarantool-operator/pkg/sdk/types"
	"tarantool-operator/pkg/sdk/workload/meta"
)

const prometheusRuleKind = "PrometheusRule"

var prometheusRuleGVR = schema.GroupVersionResource{
	Group:    PrometheusOperatorGroup,
	Version:  "v1",
	Resource: "prometheusrules",
}

func (r *Reconciler) reconcilePrometheusRule(
	ctx context.Context,
	h *cluster.Handle,
	instance string,
	ms sdktypes.ManagedServicesSpec,
) error {
	name := instance + "-alerts"
	if !ms.Metrics.Enabled || !ms.PrometheusRule.Enabled {
		return r.deletePrometheusRule(ctx, h, name)
	}
	labels := meta.BaseLabelsWith(h.Labels, instance, meta.RoleRouter)
	objLabels := map[string]string{}
	for k, v := range labels {
		objLabels[k] = v
	}
	for k, v := range ms.PrometheusRule.Labels {
		objLabels[k] = v
	}
	objLabels["prometheus"] = "kube-prometheus"
	objLabels["role"] = "alert-rules"

	obj := &unstructured.Unstructured{}
	obj.SetGroupVersionKind(operatorGVK(prometheusRuleGVR, prometheusRuleKind))
	obj.SetName(name)
	obj.SetNamespace(h.Namespace())

	_, err := controllerutil.CreateOrUpdate(ctx, r.Client, obj, func() error {
		if err := controllerutil.SetControllerReference(h.Object, obj, r.Scheme); err != nil {
			return err
		}
		obj.SetLabels(objLabels)
		ann := map[string]string{}
		for k, v := range ms.PrometheusRule.Annotations {
			ann[k] = v
		}
		obj.SetAnnotations(ann)
		spec := map[string]any{
			"groups": []any{
				map[string]any{
					"name": instance + ".rules",
					"rules": []any{
						map[string]any{
							"alert": "TarantoolMetricsTargetDown",
							"expr": fmt.Sprintf(
								`up{namespace=%q, service=%q} == 0`,
								h.Namespace(), instance+"-"+MetricsServiceSuffix,
							),
							"for": "5m",
							"labels": map[string]any{
								"severity": "warning",
							},
							"annotations": map[string]any{
								"summary":     fmt.Sprintf("Tarantool metrics target down for %s", instance),
								"description": "Prometheus cannot scrape metrics Service " + instance + "-metrics.",
							},
						},
					},
				},
			},
		}
		return unstructured.SetNestedMap(spec, obj.Object, "spec")
	})
	if err != nil {
		if prometheusCRDUnavailable(err) {
			return nil
		}
		return err
	}
	return nil
}

func (r *Reconciler) deletePrometheusRule(ctx context.Context, h *cluster.Handle, name string) error {
	return deleteOwnedPrometheusCR(ctx, r.Client, h, operatorGVK(prometheusRuleGVR, prometheusRuleKind), name)
}
