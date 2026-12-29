package webhook_test

import (
	"context"
	"encoding/json"
	"testing"

	admissionv1 "k8s.io/api/admission/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	ttv2alpha1 "tarantool-operator/operators/tt/api/v2alpha1"
	"tarantool-operator/operators/tt/webhook"
	commonv1 "tarantool-operator/pkg/sdk/api/common/v1alpha1"
)

func handleTtCreate(t *testing.T, typ string) admission.Response {
	t.Helper()
	scheme := runtime.NewScheme()
	if err := ttv2alpha1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	obj := ttv2alpha1.TtCluster{Spec: ttv2alpha1.TtClusterSpec{ConfigDelivery: commonv1.ConfigDeliverySpec{Type: typ}}}
	raw, err := json.Marshal(obj)
	if err != nil {
		t.Fatal(err)
	}
	req := admission.Request{AdmissionRequest: admissionv1.AdmissionRequest{
		Operation: admissionv1.Create,
		Object:    runtime.RawExtension{Raw: raw},
	}}
	return webhook.NewTtClusterValidator(admission.NewDecoder(scheme)).Handle(context.Background(), req)
}

func TestTtClusterValidator_RejectsEtcdDelivery(t *testing.T) {
	t.Parallel()
	if resp := handleTtCreate(t, "etcd"); resp.Allowed {
		t.Fatal("expected configDelivery.type etcd to be rejected")
	}
}

func TestTtClusterValidator_AcceptsFileDelivery(t *testing.T) {
	t.Parallel()
	for _, typ := range []string{"", "file"} {
		if resp := handleTtCreate(t, typ); !resp.Allowed {
			t.Fatalf("type %q: expected allowed: %v", typ, resp.Result)
		}
	}
}
