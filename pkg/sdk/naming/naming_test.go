package naming_test

import (
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	sdknaming "tarantool-operator/pkg/sdk/naming"
)

func TestClusterInstance(t *testing.T) {
	obj := &metav1.ObjectMeta{Name: "fallback"}
	if got := sdknaming.ClusterInstance(obj, "instance", "part-of"); got != "fallback" {
		t.Fatal(got)
	}
	obj.Labels = map[string]string{"part-of": "part"}
	if got := sdknaming.ClusterInstance(obj, "instance", "part-of"); got != "part" {
		t.Fatal(got)
	}
	obj.Labels["instance"] = "inst"
	if got := sdknaming.ClusterInstance(obj, "instance", "part-of"); got != "inst" {
		t.Fatal(got)
	}
}

func TestSecretNames(t *testing.T) {
	if sdknaming.CredentialsSecretName("demo") != "demo"+sdknaming.CredentialsSecretSuffix {
		t.Fatal("cred")
	}
	if sdknaming.TLSCertificateSecretName("demo") != "demo"+sdknaming.TLSCertificateSecretSuffix {
		t.Fatal("tls")
	}
}

func TestAtoiLabel(t *testing.T) {
	cases := map[string]int{"": 0, "0": 0, "12": 12, "x": 0}
	for in, want := range cases {
		if got := sdknaming.AtoiLabel(in); got != want {
			t.Fatalf("%q → %d", in, got)
		}
	}
}
