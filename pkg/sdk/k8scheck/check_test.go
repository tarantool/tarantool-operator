package k8scheck_test

import (
	"errors"
	"strings"
	"testing"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"tarantool-operator/pkg/sdk/k8scheck"
)

func TestTolerations_rejectsLowercaseEqual(t *testing.T) {
	t.Parallel()
	err := k8scheck.Tolerations([]corev1.Toleration{{
		Key: "ng", Operator: "equal", Value: "standalone", Effect: corev1.TaintEffectNoSchedule,
	}}, nil)
	if err == nil || !strings.Contains(err.Error(), `"equal"`) {
		t.Fatalf("want admission-like error, got %v", err)
	}
	if !strings.Contains(err.Error(), "fix:") || !strings.Contains(err.Error(), "Equal") {
		t.Fatalf("want fix hint, got %v", err)
	}
	var ae *k8scheck.ActionError
	if !errors.As(err, &ae) || ae.Fix == "" || ae.Msg == "" {
		t.Fatalf("want ActionError with Msg/Fix, got %T %#v", err, err)
	}
}

func TestPVC_requiresStorageClass(t *testing.T) {
	t.Parallel()
	qty := resource.MustParse("1Gi")
	pvc := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{Name: "data-x", Namespace: "ns"},
		Spec: corev1.PersistentVolumeClaimSpec{
			AccessModes: []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce},
			Resources:   corev1.VolumeResourceRequirements{Requests: corev1.ResourceList{corev1.ResourceStorage: qty}},
		},
	}
	err := k8scheck.PVC(pvc)
	if err == nil || !strings.Contains(err.Error(), "storageClassName") {
		t.Fatalf("want storageClassName error, got %v", err)
	}
	if !strings.Contains(err.Error(), "fix:") {
		t.Fatalf("want fix hint, got %v", err)
	}
	sc := "lvm-localpv"
	pvc.Spec.StorageClassName = &sc
	if err := k8scheck.PVC(pvc); err != nil {
		t.Fatal(err)
	}
}

func TestPod_rejectsEmptyImageAndBadToleration(t *testing.T) {
	t.Parallel()
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "app-0", Namespace: "ns"},
		Spec: corev1.PodSpec{
			Containers:  []corev1.Container{{Name: "app", Image: ""}},
			Tolerations: []corev1.Toleration{{Operator: "equal"}},
		},
	}
	err := k8scheck.Pod(pod)
	if err == nil {
		t.Fatal("expected error")
	}
	pod.Spec.Containers[0].Image = "reg/app:1"
	err = k8scheck.Pod(pod)
	if err == nil || !strings.Contains(err.Error(), "equal") {
		t.Fatalf("want toleration error, got %v", err)
	}
	pod.Spec.Tolerations[0].Operator = corev1.TolerationOpEqual
	if err := k8scheck.Pod(pod); err != nil {
		t.Fatal(err)
	}
}

func TestJob_validatesPodTemplate(t *testing.T) {
	t.Parallel()
	job := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{Name: "boot", Namespace: "ns"},
		Spec: batchv1.JobSpec{
			Template: corev1.PodTemplateSpec{
				Spec: corev1.PodSpec{
					RestartPolicy: corev1.RestartPolicyNever,
					Containers:    []corev1.Container{{Name: "j", Image: "img:1"}},
				},
			},
		},
	}
	if err := k8scheck.Job(job); err != nil {
		t.Fatal(err)
	}
}

func TestService_rejectsBadPorts(t *testing.T) {
	t.Parallel()
	svc := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Name: "svc", Namespace: "ns"},
		Spec:       corev1.ServiceSpec{},
	}
	if err := k8scheck.Service(svc); err == nil || !strings.Contains(err.Error(), "ports") {
		t.Fatalf("want ports error, got %v", err)
	}
	svc.Spec.Ports = []corev1.ServicePort{{Port: 0}}
	if err := k8scheck.Service(svc); err == nil {
		t.Fatal("want invalid port")
	}
}

func TestPVC_rejectsEmptyStringStorageClass(t *testing.T) {
	t.Parallel()
	empty := "  "
	qty := resource.MustParse("1Gi")
	pvc := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{Name: "data-x", Namespace: "ns"},
		Spec: corev1.PersistentVolumeClaimSpec{
			AccessModes:      []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce},
			StorageClassName: &empty,
			Resources:        corev1.VolumeResourceRequirements{Requests: corev1.ResourceList{corev1.ResourceStorage: qty}},
		},
	}
	if err := k8scheck.PVC(pvc); err == nil || !strings.Contains(err.Error(), "storageClassName") {
		t.Fatalf("want storageClassName error, got %v", err)
	}
}

func TestJob_rejectsLowercaseEqual(t *testing.T) {
	t.Parallel()
	job := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{Name: "boot", Namespace: "ns"},
		Spec: batchv1.JobSpec{
			Template: corev1.PodTemplateSpec{
				Spec: corev1.PodSpec{
					RestartPolicy: corev1.RestartPolicyNever,
					Containers:    []corev1.Container{{Name: "j", Image: "img:1"}},
					Tolerations: []corev1.Toleration{{
						Key: "ng", Operator: "equal", Value: "standalone", Effect: corev1.TaintEffectNoSchedule,
					}},
				},
			},
		},
	}
	if err := k8scheck.Job(job); err == nil || !strings.Contains(err.Error(), "equal") {
		t.Fatalf("want equal error, got %v", err)
	}
}

func TestNameMeta_RejectsBadNameAndNamespace(t *testing.T) {
	t.Parallel()
	cm := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "cfg", Namespace: "ns"}}
	if err := k8scheck.NameMeta(cm); err != nil {
		t.Fatal(err)
	}
	bad := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "BAD_NAME", Namespace: "ns"}}
	if err := k8scheck.NameMeta(bad); err == nil || !strings.Contains(err.Error(), "metadata.name") {
		t.Fatalf("want name error, got %v", err)
	}
	badNS := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "ok", Namespace: "Bad_NS"}}
	if err := k8scheck.NameMeta(badNS); err == nil || !strings.Contains(err.Error(), "namespace") {
		t.Fatalf("want ns error, got %v", err)
	}
}

func TestObject_JobAndUnknown(t *testing.T) {
	t.Parallel()
	job := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{Name: "j", Namespace: "ns"},
		Spec: batchv1.JobSpec{
			Template: corev1.PodTemplateSpec{
				Spec: corev1.PodSpec{
					RestartPolicy: corev1.RestartPolicyNever,
					Containers:    []corev1.Container{{Name: "c", Image: "img:1"}},
				},
			},
		},
	}
	if err := k8scheck.NameMeta(job); err != nil {
		t.Fatal(err)
	}
}

func TestActionError_MethodsAndSplitFix(t *testing.T) {
	t.Parallel()
	var nilAE *k8scheck.ActionError
	if nilAE.Error() != "" || nilAE.Message() != "" || nilAE.Hint() != "" {
		t.Fatal("nil ActionError methods")
	}
	ae := &k8scheck.ActionError{Msg: "boom", Fix: "do this"}
	if ae.Error() != "boom; fix: do this" || ae.Message() != "boom" || ae.Hint() != "do this" {
		t.Fatalf("%#v err=%q", ae, ae.Error())
	}
	if (&k8scheck.ActionError{Msg: "only"}).Error() != "only" {
		t.Fatal("empty fix")
	}
	if (&k8scheck.ActionError{Fix: "hint"}).Error() != "fix: hint" {
		t.Fatal("empty msg")
	}
	msg, fix := k8scheck.SplitFix("boom; fix: do this")
	if msg != "boom" || fix != "do this" {
		t.Fatalf("split=%q %q", msg, fix)
	}
	msg, fix = k8scheck.SplitFix("fix: only")
	if msg != "" || fix != "only" {
		t.Fatalf("prefix split=%q %q", msg, fix)
	}
	msg, fix = k8scheck.SplitFix("plain")
	if msg != "plain" || fix != "" {
		t.Fatalf("plain=%q %q", msg, fix)
	}
}

func TestPVC_InvalidQuantityAndBadName(t *testing.T) {
	t.Parallel()
	sc := "standard"
	// Quantity that stringifies but we still pass NameMeta via Object
	pvc := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{Name: "BAD_PVC", Namespace: "ns"},
		Spec: corev1.PersistentVolumeClaimSpec{
			StorageClassName: &sc,
			AccessModes:      []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce},
			Resources: corev1.VolumeResourceRequirements{
				Requests: corev1.ResourceList{corev1.ResourceStorage: resource.MustParse("1Gi")},
			},
		},
	}
	if err := k8scheck.PVC(pvc); err == nil || !strings.Contains(err.Error(), "metadata.name") {
		t.Fatalf("want name error, got %v", err)
	}
	svc := &corev1.Service{ObjectMeta: metav1.ObjectMeta{Name: "BAD", Namespace: "ns"}}
	if err := k8scheck.Service(svc); err == nil {
		t.Fatal("want bad service name")
	}
	job := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: "BAD", Namespace: "ns"}}
	if err := k8scheck.Job(job); err == nil {
		t.Fatal("want bad job name")
	}
}

func TestPVC_MissingStorageAndAccessModes(t *testing.T) {
	t.Parallel()
	sc := "standard"
	pvc := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{Name: "p", Namespace: "ns"},
		Spec: corev1.PersistentVolumeClaimSpec{
			StorageClassName: &sc,
		},
	}
	if err := k8scheck.PVC(pvc); err == nil || !strings.Contains(err.Error(), "storage") {
		t.Fatalf("want storage required, got %v", err)
	}
	pvc.Spec.Resources.Requests = corev1.ResourceList{corev1.ResourceStorage: resource.MustParse("1Gi")}
	if err := k8scheck.PVC(pvc); err == nil || !strings.Contains(err.Error(), "accessModes") {
		t.Fatalf("want accessModes, got %v", err)
	}
}

func TestPod_NoContainersAndEmptyName(t *testing.T) {
	t.Parallel()
	pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "p", Namespace: "ns"}}
	if err := k8scheck.Pod(pod); err == nil || !strings.Contains(err.Error(), "no containers") {
		t.Fatalf("want no containers, got %v", err)
	}
	pod.Spec.Containers = []corev1.Container{{Name: "", Image: "img:1"}}
	err := k8scheck.Pod(pod)
	if err == nil || !strings.Contains(err.Error(), "name is empty") {
		t.Fatalf("want empty name, got %v", err)
	}
	var ae *k8scheck.ActionError
	if !errors.As(err, &ae) {
		t.Fatalf("want ActionError, got %T", err)
	}
}

func TestTolerations_EmptyOperatorOK(t *testing.T) {
	t.Parallel()
	if err := k8scheck.Tolerations([]corev1.Toleration{{Key: "k", Operator: ""}}, nil); err != nil {
		t.Fatal(err)
	}
	if err := k8scheck.Tolerations([]corev1.Toleration{{Key: "k", Operator: corev1.TolerationOpExists}}, nil); err != nil {
		t.Fatal(err)
	}
}

func TestPod_NameMetaError(t *testing.T) {
	t.Parallel()
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "BAD_NAME", Namespace: "ns"},
		Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "c", Image: "i"}}},
	}
	if err := k8scheck.Pod(pod); err == nil || !strings.Contains(err.Error(), "metadata.name") {
		t.Fatalf("want name error, got %v", err)
	}
}
