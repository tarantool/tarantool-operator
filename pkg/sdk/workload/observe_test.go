package workload

import (
	"context"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	sdktypes "tarantool-operator/pkg/sdk/types"
)

// Merged from observe_cover_test.go
func TestObserve_ReadyAndEmpty(t *testing.T) {
	t.Parallel()
	if _, err := Observe(context.Background(), nil, nil); err == nil {
		t.Fatal("nil client")
	}
	h := testHandle()
	h.Labels = sdktypes.LabelScheme{}
	if _, err := Observe(context.Background(), fake.NewClientBuilder().Build(), h); err == nil {
		t.Fatal("labels required")
	}
	h = testHandle()
	c := fake.NewClientBuilder().Build()
	obs, err := Observe(context.Background(), c, h)
	if err != nil || obs.Ready || obs.Message == "" {
		t.Fatalf("no pods: %+v err=%v", obs, err)
	}

	trueVal := true
	owner := []metav1.OwnerReference{{APIVersion: "v1", Kind: "ConfigMap", Name: "demo", UID: "uid-1", Controller: &trueVal}}
	readyPod := func(name string) *corev1.Pod {
		return &corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{
				Name: name, Namespace: "ns", OwnerReferences: owner,
				Labels: testBaseLabels("demo", RoleStorage),
			},
			Status: corev1.PodStatus{
				Phase:      corev1.PodRunning,
				Conditions: []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionTrue}},
			},
		}
	}
	// storage 1x1 + router 1x1 = 2 desired cluster pods
	pods := []*corev1.Pod{
		readyPod("demo-storage-0-0"),
		readyPod("demo-router-0-0"),
	}
	objs := []client.Object{h.Object}
	for _, p := range pods {
		p.Labels[LabelRole] = RoleStorage
		objs = append(objs, p)
	}
	pods[1].Labels[LabelRole] = RoleRouter
	c2 := fake.NewClientBuilder().WithObjects(objs...).Build()
	obs, err = Observe(context.Background(), c2, h)
	if err != nil || !obs.Ready || obs.Reason != "PodsReady" {
		t.Fatalf("ready: %+v err=%v", obs, err)
	}
}
