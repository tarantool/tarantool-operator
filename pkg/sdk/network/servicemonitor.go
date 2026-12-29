package network

import (
	"context"
	"strings"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	"tarantool-operator/pkg/sdk/cluster"
	sdktypes "tarantool-operator/pkg/sdk/types"
	"tarantool-operator/pkg/sdk/workload/meta"
)

const (
	serviceMonitorKind    = "ServiceMonitor"
	defaultScrapeInterval = "30s"
	defaultScrapePath     = "/metrics"
)

var serviceMonitorGVR = schema.GroupVersionResource{
	Group:    PrometheusOperatorGroup,
	Version:  "v1",
	Resource: "servicemonitors",
}

func (r *Reconciler) reconcileServiceMonitor(
	ctx context.Context,
	h *cluster.Handle,
	instance string,
	ms sdktypes.ManagedServicesSpec,
) error {
	name := instance + "-" + MetricsServiceSuffix
	if !ms.Metrics.Enabled || !ms.ServiceMonitor.Enabled {
		return r.deleteServiceMonitor(ctx, h, name)
	}
	labels := meta.BaseLabelsWith(h.Labels, instance, meta.RoleRouter)
	svcLabels := map[string]string{}
	for k, v := range labels {
		svcLabels[k] = v
	}
	for k, v := range ms.ServiceMonitor.Labels {
		svcLabels[k] = v
	}
	interval := strings.TrimSpace(ms.ServiceMonitor.Interval)
	if interval == "" {
		interval = defaultScrapeInterval
	}
	path := strings.TrimSpace(ms.ServiceMonitor.ScrapePath)
	if path == "" {
		path = defaultScrapePath
	}
	scheme := strings.TrimSpace(ms.ServiceMonitor.Scheme)
	if scheme == "" {
		scheme = "http"
		if h.Plat.TLS.Enabled {
			scheme = "https"
		}
	}

	obj := &unstructured.Unstructured{}
	obj.SetGroupVersionKind(operatorGVK(serviceMonitorGVR, serviceMonitorKind))
	obj.SetName(name)
	obj.SetNamespace(h.Namespace())

	_, err := controllerutil.CreateOrUpdate(ctx, r.Client, obj, func() error {
		if err := controllerutil.SetControllerReference(h.Object, obj, r.Scheme); err != nil {
			return err
		}
		obj.SetLabels(svcLabels)
		ann := map[string]string{}
		for k, v := range ms.ServiceMonitor.Annotations {
			ann[k] = v
		}
		obj.SetAnnotations(ann)
		spec := map[string]any{
			"selector": map[string]any{
				"matchLabels": labels,
			},
			"namespaceSelector": map[string]any{
				"matchNames": []any{h.Namespace()},
			},
			"endpoints": []any{
				map[string]any{
					"port":     MetricsServiceSuffix,
					"interval": interval,
					"path":     path,
					"scheme":   scheme,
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

func (r *Reconciler) deleteServiceMonitor(ctx context.Context, h *cluster.Handle, name string) error {
	return deleteOwnedPrometheusCR(ctx, r.Client, h, operatorGVK(serviceMonitorGVR, serviceMonitorKind), name)
}
