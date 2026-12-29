package platform

import "testing"

func TestDomainPrefix(t *testing.T) {
	if Domain+"/job" != AnnJob {
		t.Fatalf("job key: %q", AnnJob)
	}
}

func TestIsOperatorManaged(t *testing.T) {
	if !IsOperatorManaged(AnnConfigFingerprint) {
		t.Fatal("expected managed")
	}
	if IsOperatorManaged("prometheus.io/scrape") {
		t.Fatal("user annotation must not match")
	}
}

func TestDefaultSchemeKeys(t *testing.T) {
	s := DefaultScheme()
	if s.RoleKey() != LabelRole || s.ClusterNameKey() != LabelClusterName {
		t.Fatalf("keys role=%q cluster=%q", s.RoleKey(), s.ClusterNameKey())
	}
}
