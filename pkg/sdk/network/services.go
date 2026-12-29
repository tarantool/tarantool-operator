package network

import (
	"context"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/intstr"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	"tarantool-operator/pkg/sdk/cluster"
	"tarantool-operator/pkg/sdk/k8scheck"
	"tarantool-operator/pkg/sdk/platform"
	"tarantool-operator/pkg/sdk/topology"
	sdktypes "tarantool-operator/pkg/sdk/types"
	"tarantool-operator/pkg/sdk/workload/meta"
)

const (
	AccessServiceSuffix         = "access"
	MetricsServiceSuffix        = "metrics"
	PrometheusOperatorGroup     = "monitoring.coreos.com"
	AnnotationManagedAdditional = platform.AnnManagedAdditional
)

// ReconcileManagedServices ensures optional client/metrics/additional Services.
func (r *Reconciler) ReconcileManagedServices(ctx context.Context, h *cluster.Handle) error {
	instance := h.Instance()
	ms := h.Plat.ManagedServices

	if err := r.reconcileRouterAccessService(ctx, h, instance, ms); err != nil {
		return err
	}
	if err := r.reconcileMetricsService(ctx, h, instance, ms); err != nil {
		return err
	}
	if err := r.reconcileServiceMonitor(ctx, h, instance, ms); err != nil {
		return err
	}
	if err := r.reconcilePrometheusRule(ctx, h, instance, ms); err != nil {
		return err
	}
	return r.reconcileAdditionalServices(ctx, h, instance, ms)
}

func (r *Reconciler) reconcileRouterAccessService(
	ctx context.Context,
	h *cluster.Handle,
	instance string,
	ms sdktypes.ManagedServicesSpec,
) error {
	name := instance + "-" + AccessServiceSuffix
	spec := ms.Router
	if !spec.Enabled {
		return r.DeleteOwnedService(ctx, h, name)
	}
	_, _, enabled := topology.RouterDesired(h.Plat.Topology)
	if !enabled {
		return r.DeleteOwnedService(ctx, h, name)
	}
	svcType := spec.Type
	if svcType == "" {
		svcType = string(corev1.ServiceTypeClusterIP)
	}
	return r.ensureTypedService(ctx, h, name, meta.BaseLabelsWith(h.Labels, instance, meta.RoleRouter),
		svcType, spec.Annotations, meta.DefaultAppPort, "iproto", false)
}

func (r *Reconciler) reconcileMetricsService(
	ctx context.Context,
	h *cluster.Handle,
	instance string,
	ms sdktypes.ManagedServicesSpec,
) error {
	name := instance + "-" + MetricsServiceSuffix
	spec := ms.Metrics
	if !spec.Enabled {
		return r.DeleteOwnedService(ctx, h, name)
	}
	svcType := spec.Type
	if svcType == "" {
		svcType = string(corev1.ServiceTypeClusterIP)
	}
	return r.ensureTypedService(ctx, h, name, meta.BaseLabelsWith(h.Labels, instance, meta.RoleRouter),
		svcType, spec.Annotations, meta.DefaultMetricsPort, "metrics", false)
}

func (r *Reconciler) reconcileAdditionalServices(
	ctx context.Context,
	h *cluster.Handle,
	instance string,
	ms sdktypes.ManagedServicesSpec,
) error {
	wanted := map[string]struct{}{}
	for i := range ms.Additional {
		a := ms.Additional[i]
		wanted[a.Name] = struct{}{}
		role := meta.RoleRouter
		if a.SelectorType == meta.RoleStorage {
			role = meta.RoleStorage
		}
		svcType := a.Type
		if svcType == "" {
			svcType = string(corev1.ServiceTypeClusterIP)
		}
		if err := r.ensureTypedService(ctx, h, a.Name, meta.BaseLabelsWith(h.Labels, instance, role),
			svcType, a.Annotations, meta.DefaultAppPort, "iproto", true); err != nil {
			return fmt.Errorf("additional service %q: %w", a.Name, err)
		}
	}
	return r.deleteOrphanAdditionalServices(ctx, h, instance, wanted)
}

func (r *Reconciler) deleteOrphanAdditionalServices(
	ctx context.Context,
	h *cluster.Handle,
	instance string,
	wanted map[string]struct{},
) error {
	ls := h.Labels
	if ls.AppNameKey == "" {
		ls = meta.DefaultLabelScheme()
	}
	var list corev1.ServiceList
	if err := r.Client.List(ctx, &list, client.InNamespace(h.Namespace()), client.MatchingLabels{
		ls.AppNameKey:  ls.AppNameVal,
		ls.InstanceKey: instance,
	}); err != nil {
		return err
	}
	reserved := reservedServiceNames(instance)
	for i := range list.Items {
		svc := &list.Items[i]
		if !metav1.IsControlledBy(svc, h.Object) {
			continue
		}
		if _, ok := reserved[svc.Name]; ok {
			continue
		}
		if _, ok := wanted[svc.Name]; ok {
			continue
		}
		if svc.Annotations == nil || svc.Annotations[AnnotationManagedAdditional] != "true" {
			continue
		}
		if err := r.Client.Delete(ctx, svc); err != nil && !apierrors.IsNotFound(err) {
			return err
		}
	}
	return nil
}

func reservedServiceNames(instance string) map[string]struct{} {
	return map[string]struct{}{
		instance + "-router":                  {},
		instance + "-" + AccessServiceSuffix:  {},
		instance + "-" + MetricsServiceSuffix: {},
	}
}

// RouterHeadlessEnabled reports whether the router headless Service should exist.
func RouterHeadlessEnabled(h *cluster.Handle) bool {
	return h.Plat.ManagedServices.RouterHeadless.Enabled
}

// StorageHeadlessEnabled reports whether storage headless Services should exist.
func StorageHeadlessEnabled(h *cluster.Handle) bool {
	return h.Plat.ManagedServices.StorageHeadless.Enabled
}

// RouterHeadlessAnnotations returns optional annotations for the router headless Service.
func RouterHeadlessAnnotations(h *cluster.Handle) map[string]string {
	return h.Plat.ManagedServices.RouterHeadless.Annotations
}

// StorageHeadlessAnnotations returns optional annotations for storage headless Services.
func StorageHeadlessAnnotations(h *cluster.Handle) map[string]string {
	return h.Plat.ManagedServices.StorageHeadless.Annotations
}

func (r *Reconciler) ensureTypedService(
	ctx context.Context,
	h *cluster.Handle,
	name string,
	selector map[string]string,
	svcType string,
	annotations map[string]string,
	port int32,
	portName string,
	markAdditional bool,
) error {
	svc := &corev1.Service{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: h.Namespace()}}
	_, err := controllerutil.CreateOrUpdate(ctx, r.Client, svc, func() error {
		if err := controllerutil.SetControllerReference(h.Object, svc, r.Scheme); err != nil {
			return err
		}
		svc.Labels = selector
		ApplyServiceAnnotations(svc, annotations, markAdditional)
		svc.Spec.Type = corev1.ServiceType(svcType)
		svc.Spec.Selector = selector
		svc.Spec.PublishNotReadyAddresses = false
		if svc.Spec.ClusterIP == corev1.ClusterIPNone {
			svc.Spec.ClusterIP = ""
		}
		ports := []corev1.ServicePort{{
			Name: portName, Port: port, TargetPort: intstr.FromInt32(port), Protocol: corev1.ProtocolTCP,
		}}
		svc.Spec.Ports = ports
		return k8scheck.Service(svc)
	})
	return err
}

// ApplyServiceAnnotations merges user annotations and the additional marker.
func ApplyServiceAnnotations(svc *corev1.Service, annotations map[string]string, markAdditional bool) {
	if svc.Annotations == nil {
		svc.Annotations = map[string]string{}
	}
	for k, v := range annotations {
		svc.Annotations[k] = v
	}
	if markAdditional {
		svc.Annotations[AnnotationManagedAdditional] = "true"
	} else {
		delete(svc.Annotations, AnnotationManagedAdditional)
	}
}

// DeleteOwnedService deletes a cluster-owned Service by name if present.
func (r *Reconciler) DeleteOwnedService(ctx context.Context, h *cluster.Handle, name string) error {
	svc := &corev1.Service{}
	key := types.NamespacedName{Namespace: h.Namespace(), Name: name}
	if err := r.Client.Get(ctx, key, svc); err != nil {
		if apierrors.IsNotFound(err) {
			return nil
		}
		return err
	}
	if !metav1.IsControlledBy(svc, h.Object) {
		return nil
	}
	if err := r.Client.Delete(ctx, svc); err != nil && !apierrors.IsNotFound(err) {
		return err
	}
	return nil
}

// EnsureHeadlessService creates/updates a headless Service for stable Pod DNS.
func (r *Reconciler) EnsureHeadlessService(
	ctx context.Context,
	h *cluster.Handle,
	name string,
	selector map[string]string,
	port int32,
	portName string,
	withMetrics bool,
	annotations map[string]string,
) error {
	svc := &corev1.Service{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: h.Namespace()}}
	_, err := controllerutil.CreateOrUpdate(ctx, r.Client, svc, func() error {
		if err := controllerutil.SetControllerReference(h.Object, svc, r.Scheme); err != nil {
			return err
		}
		svc.Labels = selector
		ApplyServiceAnnotations(svc, annotations, false)
		svc.Spec.Type = corev1.ServiceTypeClusterIP
		svc.Spec.ClusterIP = corev1.ClusterIPNone
		svc.Spec.PublishNotReadyAddresses = true
		svc.Spec.Selector = selector
		ports := []corev1.ServicePort{{
			Name: portName, Port: port, TargetPort: intstr.FromInt32(port), Protocol: corev1.ProtocolTCP,
		}}
		if withMetrics {
			ports = append(ports, corev1.ServicePort{
				Name: MetricsServiceSuffix, Port: meta.DefaultMetricsPort, TargetPort: intstr.FromInt32(meta.DefaultMetricsPort), Protocol: corev1.ProtocolTCP,
			})
		}
		svc.Spec.Ports = ports
		return k8scheck.Service(svc)
	})
	return err
}
