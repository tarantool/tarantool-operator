// Package k8scheck validates objects the operator is about to Create.
// Fake clients skip apiserver admission; these checks catch stand footguns early
// (toleration operator case, empty StorageClass, bad names/sizes).
// Every error includes an actionable fix: hint (Failure clarity).
package k8scheck

import (
	"errors"
	"fmt"
	"strings"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/api/validation"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation/field"
)

const (
	fixTolerationOp = "set tolerations[].operator to Equal or Exists (case-sensitive; chart typo \"equal\" is invalid); re-apply CR/chart"
	fixStorageClass = "set persistence.storageClassName on the storage group (chart value storage.persistence.storageClassName). The operator does not assume a default StorageClass. List the choices with kubectl get storageclass"
	fixPVCSize      = "set Spec persistence volumeSize/size to a valid Quantity (e.g. 8Gi)"
	fixPVCAccess    = "set PVC accessModes (usually [ReadWriteOnce]) on chart PVC volumeClaimTemplates"
	fixEmptyImage   = "set Spec image repository+tag (tarantool / jobs image)"
	fixServicePort  = "ensure Service ports have port > 0"
	fixDNSName      = "use a DNS-1123 subdomain for metadata.name / DNS label for namespace"
)

func NameMeta(obj metav1.Object) error {
	name := obj.GetName()
	ns := obj.GetNamespace()
	if nameErrs := validation.NameIsDNSSubdomain(name, false); len(nameErrs) > 0 {
		return fail(fmt.Sprintf("metadata.name %q: %s", name, strings.Join(nameErrs, "; ")), fixDNSName)
	}
	if ns != "" {
		if nsErrs := validation.NameIsDNSLabel(ns, false); len(nsErrs) > 0 {
			return fail(fmt.Sprintf("metadata.namespace %q: %s", ns, strings.Join(nsErrs, "; ")), fixDNSName)
		}
	}
	return nil
}

func Pod(pod *corev1.Pod) error {
	if err := NameMeta(pod); err != nil {
		return err
	}
	if len(pod.Spec.Containers) == 0 {
		return fail(fmt.Sprintf("pod %s: no containers", pod.Name), fixEmptyImage)
	}
	for i, c := range pod.Spec.Containers {
		if strings.TrimSpace(c.Image) == "" {
			return fail(fmt.Sprintf("pod %s: containers[%d].image is empty", pod.Name, i), fixEmptyImage)
		}
		if strings.TrimSpace(c.Name) == "" {
			return fail(fmt.Sprintf("pod %s: containers[%d].name is empty", pod.Name, i),
				"set a non-empty container name in the operator workload template")
		}
	}
	if err := Tolerations(pod.Spec.Tolerations, field.NewPath("spec", "tolerations")); err != nil {
		var ae *ActionError
		if errors.As(err, &ae) {
			return fail(fmt.Sprintf("pod %s: %s", pod.Name, ae.Msg), ae.Fix)
		}
		return fail(fmt.Sprintf("pod %s: %v", pod.Name, err), fixTolerationOp)
	}
	return nil
}

func PVC(pvc *corev1.PersistentVolumeClaim) error {
	if err := NameMeta(pvc); err != nil {
		return err
	}
	qty, ok := pvc.Spec.Resources.Requests[corev1.ResourceStorage]
	if !ok || qty.IsZero() {
		return fail(fmt.Sprintf("pvc %s: spec.resources.requests.storage is required", pvc.Name), fixPVCSize)
	}
	if _, err := resource.ParseQuantity(qty.String()); err != nil {
		return fail(fmt.Sprintf("pvc %s: storage %q invalid: %v", pvc.Name, qty.String(), err), fixPVCSize)
	}
	// Clusters without a default StorageClass leave PVCs Pending forever.
	if pvc.Spec.StorageClassName == nil || strings.TrimSpace(*pvc.Spec.StorageClassName) == "" {
		return fail(fmt.Sprintf("pvc %s: spec.storageClassName is required (no default StorageClass assumed)", pvc.Name), fixStorageClass)
	}
	if len(pvc.Spec.AccessModes) == 0 {
		return fail(fmt.Sprintf("pvc %s: accessModes required", pvc.Name), fixPVCAccess)
	}
	return nil
}

func Service(svc *corev1.Service) error {
	if err := NameMeta(svc); err != nil {
		return err
	}
	if len(svc.Spec.Ports) == 0 {
		return fail(fmt.Sprintf("service %s: ports required", svc.Name), fixServicePort)
	}
	for i, p := range svc.Spec.Ports {
		if p.Port <= 0 {
			return fail(fmt.Sprintf("service %s: ports[%d].port invalid", svc.Name, i), fixServicePort)
		}
	}
	return nil
}

func Job(job *batchv1.Job) error {
	if err := NameMeta(job); err != nil {
		return err
	}
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: job.Name, Namespace: job.Namespace},
		Spec:       job.Spec.Template.Spec,
	}
	if err := Pod(pod); err != nil {
		var ae *ActionError
		if errors.As(err, &ae) {
			return fail(fmt.Sprintf("job %s template: %s", job.Name, ae.Msg), ae.Fix)
		}
		return fail(fmt.Sprintf("job %s template: %v", job.Name, err), "fix job pod template Spec")
	}
	return nil
}

// Tolerations enforces K8s case-sensitive Toleration.operator (Equal|Exists).
func Tolerations(tol []corev1.Toleration, path *field.Path) error {
	if path == nil {
		path = field.NewPath("tolerations")
	}
	for i, t := range tol {
		op := string(t.Operator)
		switch op {
		case string(corev1.TolerationOpEqual), string(corev1.TolerationOpExists), "":
			continue
		default:
			return fail(fmt.Sprintf("%s: Unsupported value: %q: supported values: %q, %q",
				path.Index(i).Child("operator"), op,
				corev1.TolerationOpEqual, corev1.TolerationOpExists), fixTolerationOp)
		}
	}
	return nil
}
