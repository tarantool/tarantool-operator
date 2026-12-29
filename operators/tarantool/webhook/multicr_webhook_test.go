package webhook_test

import (
	"context"
	"encoding/json"
	"testing"

	admissionv1 "k8s.io/api/admission/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	tarantoolv1alpha1 "tarantool-operator/operators/tarantool/api/v1alpha1"
	"tarantool-operator/operators/tarantool/webhook"
	commonv1 "tarantool-operator/pkg/sdk/api/common/v1alpha1"
)

func handleTarantoolCreate(t *testing.T, storage commonv1.ConfigStorageSpec) admission.Response {
	t.Helper()
	scheme := runtime.NewScheme()
	if err := tarantoolv1alpha1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	obj := tarantoolv1alpha1.TarantoolCluster{Spec: tarantoolv1alpha1.TarantoolClusterSpec{ConfigStorage: storage}}
	raw, err := json.Marshal(obj)
	if err != nil {
		t.Fatal(err)
	}
	req := admission.Request{AdmissionRequest: admissionv1.AdmissionRequest{
		Operation: admissionv1.Create,
		Object:    runtime.RawExtension{Raw: raw},
	}}
	return webhook.NewTarantoolClusterValidator(admission.NewDecoder(scheme)).Handle(context.Background(), req)
}

func TestTarantoolClusterValidator_RejectsMissingFileStorage(t *testing.T) {
	t.Parallel()
	resp := handleTarantoolCreate(t, commonv1.ConfigStorageSpec{})
	if resp.Allowed {
		t.Fatal("expected empty config storage to be rejected")
	}
}

func TestTarantoolClusterValidator_AcceptsFileStorage(t *testing.T) {
	t.Parallel()
	resp := handleTarantoolCreate(t, commonv1.ConfigStorageSpec{File: &commonv1.FileConfigStorageSpec{}})
	if !resp.Allowed {
		t.Fatalf("expected file config storage to be allowed: %v", resp.Result)
	}
}
