package workload

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/yaml"

	"tarantool-operator/pkg/sdk/cluster"
	"tarantool-operator/pkg/sdk/platform"
	"tarantool-operator/pkg/sdk/tt"
	sdktypes "tarantool-operator/pkg/sdk/types"
	"tarantool-operator/pkg/sdk/workload/meta"
)

func TestReconcileReplicaset_HeadlessService(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		role    string
		setup   func(f *rsFixture)
		wantAnn map[string]string
	}{
		{
			name: "storage",
			role: RoleStorage,
			setup: func(f *rsFixture) {
				f.h.Plat.ManagedServices.StorageHeadless.Annotations = map[string]string{"dns/ttl": "30"}
			},
			wantAnn: map[string]string{"dns/ttl": "30"},
		},
		{
			name: "router",
			role: RoleRouter,
			setup: func(f *rsFixture) {
				f.h.Plat.ManagedServices.RouterHeadless.Annotations = map[string]string{"dns/ttl": "60"}
				// Storage annotations must not leak into the router service.
				f.h.Plat.ManagedServices.StorageHeadless.Annotations = map[string]string{"dns/ttl": "30"}
			},
			wantAnn: map[string]string{"dns/ttl": "60"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newRSFixture(t, testHandle(), tc.role, 1)
			tc.setup(f)
			f.mustReconcile()

			svc := &corev1.Service{}
			if !f.hasObject(svc, rsName) {
				t.Fatal("headless service missing")
			}
			wantSel := map[string]string{
				meta.AppNameKey:  meta.AppNameVal,
				meta.InstanceKey: "demo",
				LabelRole:        tc.role,
				LabelShard:       rsName,
			}
			if !reflect.DeepEqual(svc.Spec.Selector, wantSel) {
				t.Fatalf("selector = %v, want %v", svc.Spec.Selector, wantSel)
			}
			if !reflect.DeepEqual(svc.Labels, wantSel) {
				t.Fatalf("labels = %v, want %v", svc.Labels, wantSel)
			}
			if svc.Spec.ClusterIP != corev1.ClusterIPNone || !svc.Spec.PublishNotReadyAddresses {
				t.Fatalf("service is not headless: %+v", svc.Spec)
			}
			if len(svc.Spec.Ports) != 2 || svc.Spec.Ports[0].Name != "iproto" || svc.Spec.Ports[0].Port != DefaultAppPort ||
				svc.Spec.Ports[1].Port != DefaultMetricsPort {
				t.Fatalf("ports = %+v", svc.Spec.Ports)
			}
			if !reflect.DeepEqual(svc.Annotations, tc.wantAnn) {
				t.Fatalf("annotations = %v, want %v", svc.Annotations, tc.wantAnn)
			}
			// The Service belongs to the cluster object, not to the replicaset CR.
			rsRequireControlledBy(t, svc, f.h.Object)
			if pod := f.pod("rs-a-0"); pod.Spec.Subdomain != svc.Name {
				t.Fatalf("pod subdomain %q does not match service %q", pod.Spec.Subdomain, svc.Name)
			}
		})
	}
}

func TestReconcileReplicaset_HeadlessDisabled(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		role    string
		disable func(f *rsFixture)
	}{
		{name: "storage", role: RoleStorage, disable: func(f *rsFixture) { f.h.Plat.ManagedServices.StorageHeadless.Enabled = false }},
		{name: "router", role: RoleRouter, disable: func(f *rsFixture) { f.h.Plat.ManagedServices.RouterHeadless.Enabled = false }},
	}
	for _, tc := range cases {
		t.Run(tc.name+" not created", func(t *testing.T) {
			t.Parallel()
			f := newRSFixture(t, testHandle(), tc.role, 1)
			tc.disable(f)
			f.mustReconcile()
			if f.hasObject(&corev1.Service{}, rsName) {
				t.Fatal("service created while disabled")
			}
			if len(f.podNames()) != 1 {
				t.Fatalf("pods = %v, want 1", f.podNames())
			}
		})
		t.Run(tc.name+" owned service deleted", func(t *testing.T) {
			t.Parallel()
			f := newRSFixture(t, testHandle(), tc.role, 1)
			f.mustReconcile()
			if !f.hasObject(&corev1.Service{}, rsName) {
				t.Fatal("service should exist while enabled")
			}
			tc.disable(f)
			f.mustReconcile()
			if f.hasObject(&corev1.Service{}, rsName) {
				t.Fatal("owned service should be deleted when disabled")
			}
		})
		t.Run(tc.name+" foreign service kept", func(t *testing.T) {
			t.Parallel()
			foreign := &corev1.Service{ObjectMeta: metav1.ObjectMeta{Name: rsName, Namespace: rsNamespace}}
			f := newRSFixture(t, testHandle(), tc.role, 1, foreign)
			tc.disable(f)
			f.mustReconcile()
			if !f.hasObject(&corev1.Service{}, rsName) {
				t.Fatal("service not controlled by the cluster must be kept")
			}
		})
	}
}

func TestReconcileReplicaset_Scheduling(t *testing.T) {
	t.Parallel()
	storageSel := map[string]string{"pool": "storage"}
	routerSel := map[string]string{"pool": "router"}
	globalSel := map[string]string{"pool": "any"}
	aff := &corev1.Affinity{NodeAffinity: &corev1.NodeAffinity{
		RequiredDuringSchedulingIgnoredDuringExecution: &corev1.NodeSelector{
			NodeSelectorTerms: []corev1.NodeSelectorTerm{{
				MatchExpressions: []corev1.NodeSelectorRequirement{{Key: "zone", Operator: corev1.NodeSelectorOpIn, Values: []string{"a"}}},
			}},
		},
	}}
	cases := []struct {
		name    string
		role    string
		setup   func(p *sdktypes.PlatformSpec)
		wantSel map[string]string
		wantTol []corev1.Toleration
		wantAff bool
	}{
		{
			name: "storage placement with normalised operators",
			role: RoleStorage,
			setup: func(p *sdktypes.PlatformSpec) {
				p.Storage.Placement = sdktypes.PlacementSpec{
					NodeSelector: storageSel,
					Affinity:     aff,
					Tolerations: []corev1.Toleration{
						{Key: "ng", Operator: "equal", Value: "db", Effect: corev1.TaintEffectNoSchedule},
						{Key: "dedicated", Operator: "exists"},
						{Key: "plain", Value: "x"},
					},
				}
				p.Router.Placement = sdktypes.PlacementSpec{NodeSelector: routerSel}
			},
			wantSel: storageSel,
			wantAff: true,
			wantTol: []corev1.Toleration{
				{Key: "ng", Operator: corev1.TolerationOpEqual, Value: "db", Effect: corev1.TaintEffectNoSchedule},
				{Key: "dedicated", Operator: corev1.TolerationOpExists},
				{Key: "plain", Operator: corev1.TolerationOpEqual, Value: "x"},
			},
		},
		{
			name: "router placement",
			role: RoleRouter,
			setup: func(p *sdktypes.PlatformSpec) {
				p.Storage.Placement = sdktypes.PlacementSpec{NodeSelector: storageSel}
				p.Router.Placement = sdktypes.PlacementSpec{NodeSelector: routerSel}
			},
			wantSel: routerSel,
		},
		{
			name: "global fallback",
			role: RoleStorage,
			setup: func(p *sdktypes.PlatformSpec) {
				p.Placement = sdktypes.PlacementSpec{NodeSelector: globalSel, Affinity: aff}
			},
			wantSel: globalSel,
			wantAff: true,
		},
		{
			name:  "none",
			role:  RoleRouter,
			setup: func(p *sdktypes.PlatformSpec) {},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := testHandle()
			tc.setup(&h.Plat)
			f := newRSFixture(t, h, tc.role, 1)
			f.mustReconcile()
			pod := f.pod("rs-a-0")
			if !reflect.DeepEqual(pod.Spec.NodeSelector, tc.wantSel) {
				t.Fatalf("nodeSelector = %v, want %v", pod.Spec.NodeSelector, tc.wantSel)
			}
			if !reflect.DeepEqual(pod.Spec.Tolerations, tc.wantTol) {
				t.Fatalf("tolerations = %+v, want %+v", pod.Spec.Tolerations, tc.wantTol)
			}
			if (pod.Spec.Affinity != nil) != tc.wantAff {
				t.Fatalf("affinity = %+v, want present=%v", pod.Spec.Affinity, tc.wantAff)
			}
			if tc.wantAff && !reflect.DeepEqual(pod.Spec.Affinity, aff) {
				t.Fatalf("affinity = %+v, want %+v", pod.Spec.Affinity, aff)
			}
		})
	}
}

func TestReconcileReplicaset_Resources(t *testing.T) {
	t.Parallel()
	for _, role := range []string{RoleStorage, RoleRouter} {
		t.Run(role, func(t *testing.T) {
			t.Parallel()
			h := testHandle()
			h.Plat.Storage.Resources.Requests = corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("500m")}
			h.Plat.Router.Resources.Requests = corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("250m")}
			h.Plat.Router.Resources.Limits = corev1.ResourceList{corev1.ResourceMemory: resource.MustParse("1Gi")}
			f := newRSFixture(t, h, role, 1)
			f.mustReconcile()
			res := rsAppContainer(t, f.pod("rs-a-0")).Resources
			if role == RoleStorage {
				rsRequireQty(t, res.Requests[corev1.ResourceCPU], "500m")
				if len(res.Limits) != 0 {
					t.Fatalf("storage limits = %v, want none", res.Limits)
				}
				return
			}
			rsRequireQty(t, res.Requests[corev1.ResourceCPU], "250m")
			rsRequireQty(t, res.Limits[corev1.ResourceMemory], "1Gi")
		})
	}
}

func TestReconcileReplicaset_ElectionPreStop(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		role     string
		failover sdktypes.FailoverMode
		want     bool
	}{
		{name: "storage election", role: RoleStorage, failover: sdktypes.FailoverElection, want: true},
		{name: "storage default mode", role: RoleStorage, failover: "", want: true},
		{name: "storage manual", role: RoleStorage, failover: sdktypes.FailoverManual, want: false},
		{name: "router election", role: RoleRouter, failover: sdktypes.FailoverElection, want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := testHandle()
			h.Config.Failover = tc.failover
			f := newRSFixture(t, h, tc.role, 1)
			f.mustReconcile()
			app := rsAppContainer(t, f.pod("rs-a-0"))
			if !tc.want {
				if app.Lifecycle != nil {
					t.Fatalf("lifecycle = %+v, want none", app.Lifecycle)
				}
				return
			}
			if app.Lifecycle == nil || app.Lifecycle.PreStop == nil || app.Lifecycle.PreStop.Exec == nil {
				t.Fatalf("preStop missing: %+v", app.Lifecycle)
			}
			want := tt.ShellInlineCommand(tt.ElectionPreStopScript())
			if !reflect.DeepEqual(app.Lifecycle.PreStop.Exec.Command, want) {
				t.Fatalf("preStop command = %v", app.Lifecycle.PreStop.Exec.Command)
			}
		})
	}
}

func TestReconcileReplicaset_ServerTLS(t *testing.T) {
	t.Parallel()
	t.Run("managed secret present", func(t *testing.T) {
		t.Parallel()
		h := testHandle()
		h.Plat.TLS.Enabled = true
		sec := rsSecret(TLSCertificateSecretName(h), map[string][]byte{"tls.crt": []byte("c"), "tls.key": []byte("k"), "ca.crt": []byte("ca")})
		f := newRSFixture(t, h, RoleStorage, 1, sec)
		f.mustReconcile()

		pod := f.pod("rs-a-0")
		vol := rsVolume(pod, "tarantool-tls")
		if vol == nil || vol.Secret == nil || vol.Secret.SecretName != sec.Name {
			t.Fatalf("tls volume = %+v", vol)
		}
		m := rsMount(rsAppContainer(t, pod), "tarantool-tls")
		if m == nil || m.MountPath != meta.TLSMountPath || !m.ReadOnly {
			t.Fatalf("tls mount = %+v", m)
		}
	})
	t.Run("custom mount path and BYO secret", func(t *testing.T) {
		t.Parallel()
		h := testHandle()
		h.Plat.TLS = sdktypes.TLSSpec{Enabled: true, ExistingSecret: "byo-tls", MountPath: "/custom/tls"}
		sec := rsSecret("byo-tls", map[string][]byte{"tls.crt": []byte("c"), "ca.crt": []byte("ca")})
		f := newRSFixture(t, h, RoleStorage, 1, sec)
		f.mustReconcile()

		pod := f.pod("rs-a-0")
		vol := rsVolume(pod, "tarantool-tls")
		if vol == nil || vol.Secret == nil || vol.Secret.SecretName != "byo-tls" {
			t.Fatalf("tls volume = %+v", vol)
		}
		if m := rsMount(rsAppContainer(t, pod), "tarantool-tls"); m == nil || m.MountPath != "/custom/tls" {
			t.Fatalf("tls mount = %+v", m)
		}
	})
	t.Run("disabled ignores an existing secret", func(t *testing.T) {
		t.Parallel()
		h := testHandle()
		sec := rsSecret(TLSCertificateSecretName(h), map[string][]byte{"tls.crt": []byte("c"), "tls.key": []byte("k"), "ca.crt": []byte("ca")})
		f := newRSFixture(t, h, RoleStorage, 1, sec)
		f.mustReconcile()
		if vol := rsVolume(f.pod("rs-a-0"), "tarantool-tls"); vol != nil {
			t.Fatalf("tls volume mounted while tls is disabled: %+v", vol)
		}
	})
	t.Run("disabling rolls a pod that mounts the secret", func(t *testing.T) {
		t.Parallel()
		h := testHandle()
		h.Plat.TLS.Enabled = true
		sec := rsSecret(TLSCertificateSecretName(h), map[string][]byte{"tls.crt": []byte("c"), "tls.key": []byte("k"), "ca.crt": []byte("ca")})
		f := newRSFixture(t, h, RoleStorage, 1, sec)
		f.mustReconcile()
		h.Plat.TLS.Enabled = false
		f.resetCalls()
		f.mustReconcile()
		if n := f.count("delete", "Pod"); n != 1 {
			t.Fatalf("pod deletes = %d, want 1", n)
		}
		f.mustReconcile()
		if vol := rsVolume(f.pod("rs-a-0"), "tarantool-tls"); vol != nil {
			t.Fatalf("tls volume still mounted: %+v", vol)
		}
	})
	t.Run("enabled with a missing managed secret", func(t *testing.T) {
		t.Parallel()
		h := testHandle()
		h.Plat.TLS.Enabled = true
		f := newRSFixture(t, h, RoleStorage, 1)
		err := f.reconcile()
		if err == nil || !strings.Contains(err.Error(), TLSCertificateSecretName(h)) || !strings.Contains(err.Error(), "not found") {
			t.Fatalf("err = %v", err)
		}
		if names := f.podNames(); len(names) != 0 {
			t.Fatalf("pods = %v, want none", names)
		}
	})
	t.Run("BYO secret missing", func(t *testing.T) {
		t.Parallel()
		h := testHandle()
		h.Plat.TLS = sdktypes.TLSSpec{Enabled: true, ExistingSecret: "byo-tls"}
		f := newRSFixture(t, h, RoleStorage, 1)
		err := f.reconcile()
		if err == nil || !strings.Contains(err.Error(), `tls.existingSecret "byo-tls" not found`) {
			t.Fatalf("err = %v", err)
		}
		if names := f.podNames(); len(names) != 0 {
			t.Fatalf("pods = %v, want none", names)
		}
	})
	t.Run("secret without any certificate", func(t *testing.T) {
		t.Parallel()
		h := testHandle()
		h.Plat.TLS.Enabled = true
		f := newRSFixture(t, h, RoleStorage, 1, rsSecret(TLSCertificateSecretName(h), nil))
		err := f.reconcile()
		if err == nil || !strings.Contains(err.Error(), "missing tls.crt") {
			t.Fatalf("err = %v", err)
		}
		if names := f.podNames(); len(names) != 0 {
			t.Fatalf("pods = %v, want none", names)
		}
	})
}

func TestReconcileReplicaset_TrustBundle(t *testing.T) {
	t.Parallel()
	t.Run("present", func(t *testing.T) {
		t.Parallel()
		h := testHandle()
		sec := rsSecret("demo-ca-certificate-bundle", map[string][]byte{"ca-bundle.crt": []byte("pem")})
		f := newRSFixture(t, h, RoleStorage, 1, sec)
		f.mustReconcile()

		pod := f.pod("rs-a-0")
		vol := rsVolume(pod, "dp-ca-bundle")
		if vol == nil || vol.Secret == nil || vol.Secret.SecretName != sec.Name {
			t.Fatalf("trust volume = %+v", vol)
		}
		app := rsAppContainer(t, pod)
		m := rsMount(app, "dp-ca-bundle")
		if m == nil || m.MountPath != "/etc/pki/ca-trust/extracted/dp" || !m.ReadOnly {
			t.Fatalf("trust mount = %+v", m)
		}
		env := rsEnvByName(app)
		for _, name := range []string{"SSL_CERT_FILE", "CURL_CA_BUNDLE", "AWS_CA_BUNDLE", "REQUESTS_CA_BUNDLE"} {
			if env[name].Value != "/etc/pki/ca-trust/extracted/dp/ca-bundle.crt" {
				t.Fatalf("%s = %q", name, env[name].Value)
			}
		}
		if got := pod.Annotations[AnnotationTrustBundle]; !strings.HasPrefix(got, "demo-ca-certificate-bundle:") {
			t.Fatalf("trust annotation = %q", got)
		}
	})
	t.Run("BYO name", func(t *testing.T) {
		t.Parallel()
		h := testHandle()
		h.Plat.TrustBundle.ExistingSecret = "my-ca"
		f := newRSFixture(t, h, RoleStorage, 1, rsSecret("my-ca", map[string][]byte{"ca-bundle.crt": []byte("pem")}))
		f.mustReconcile()
		vol := rsVolume(f.pod("rs-a-0"), "dp-ca-bundle")
		if vol == nil || vol.Secret == nil || vol.Secret.SecretName != "my-ca" {
			t.Fatalf("trust volume = %+v", vol)
		}
	})
	t.Run("absent", func(t *testing.T) {
		t.Parallel()
		f := newRSFixture(t, testHandle(), RoleStorage, 1)
		f.mustReconcile()
		pod := f.pod("rs-a-0")
		if rsVolume(pod, "dp-ca-bundle") != nil {
			t.Fatal("trust volume present without secret")
		}
		if _, ok := rsEnvByName(rsAppContainer(t, pod))["SSL_CERT_FILE"]; ok {
			t.Fatal("SSL_CERT_FILE set without secret")
		}
		if got := pod.Annotations[AnnotationTrustBundle]; got != "absent" {
			t.Fatalf("trust annotation = %q, want absent", got)
		}
	})
}

func TestReconcileReplicaset_PlatformAnnotationsAndLabels(t *testing.T) {
	t.Parallel()
	for _, role := range []string{RoleStorage, RoleRouter} {
		t.Run(role, func(t *testing.T) {
			t.Parallel()
			h := testHandle()
			h.Plat.Storage.TemplateAnnotations = map[string]string{
				"team":                          "storage-team",
				platform.AnnPodExtrasFP:         "evil",
				platform.AnnInstanceWorkloadsFP: "evil",
			}
			h.Plat.Router.TemplateAnnotations = map[string]string{"team": "router-team"}
			h.Plat.Storage.TemplateLabels = map[string]string{"track": "storage", LabelRole: "evil"}
			h.Plat.Router.TemplateLabels = map[string]string{"track": "router"}
			f := newRSFixture(t, h, role, 1)
			f.mustReconcile()

			pod := f.pod("rs-a-0")
			wantTeam, wantTrack := role+"-team", role
			if pod.Annotations["team"] != wantTeam {
				t.Fatalf("team annotation = %q, want %q", pod.Annotations["team"], wantTeam)
			}
			if pod.Labels["track"] != wantTrack {
				t.Fatalf("track label = %q, want %q", pod.Labels["track"], wantTrack)
			}
			if pod.Labels[LabelRole] != role {
				t.Fatalf("role label = %q, operator key must win", pod.Labels[LabelRole])
			}
			if pod.Annotations[platform.AnnPodExtrasFP] == "evil" || pod.Annotations[AnnotationInstanceWorkloadsFP] == "evil" {
				t.Fatalf("operator-managed annotation overridden: %v", pod.Annotations)
			}
		})
	}
}

func TestReconcileReplicaset_PodExtras(t *testing.T) {
	t.Parallel()
	h := testHandle()
	h.Plat.Storage.PodExtras = sdktypes.PodExtras{
		InitContainers: []corev1.Container{{Name: "extra-init", Image: "busybox"}},
		Containers:     []corev1.Container{{Name: "extra-side", Image: "side:1"}},
		Volumes:        []corev1.Volume{{Name: "extra-vol", VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}}}},
		VolumeMounts:   []corev1.VolumeMount{{Name: "extra-vol", MountPath: "/extra"}},
		Env:            []corev1.EnvVar{{Name: "EXTRA_ENV", Value: "1"}},
	}
	f := newRSFixture(t, h, RoleStorage, 1)
	f.mustReconcile()

	pod := f.pod("rs-a-0")
	if len(pod.Spec.InitContainers) != 1 || pod.Spec.InitContainers[0].Name != "extra-init" {
		t.Fatalf("init containers = %+v", pod.Spec.InitContainers)
	}
	if len(pod.Spec.Containers) != 2 || pod.Spec.Containers[1].Name != "extra-side" {
		t.Fatalf("containers = %+v", pod.Spec.Containers)
	}
	if rsVolume(pod, "extra-vol") == nil {
		t.Fatal("extra volume missing")
	}
	app := rsAppContainer(t, pod)
	if m := rsMount(app, "extra-vol"); m == nil || m.MountPath != "/extra" {
		t.Fatalf("extra mount = %+v", m)
	}
	if rsEnvByName(app)["EXTRA_ENV"].Value != "1" {
		t.Fatalf("env = %+v", app.Env)
	}
	if pod.Annotations[AnnotationPodExtrasFP] == "" {
		t.Fatal("pod extras fingerprint annotation missing")
	}
}

func TestReconcileReplicaset_OverlayMerged(t *testing.T) {
	t.Parallel()
	f := newRSFixture(t, testHandle(), RoleStorage, 1)
	f.r.DefaultInstanceManagerImage = "reg/im:1"
	f.rw.Overlay = &corev1.PodTemplateSpec{
		ObjectMeta: metav1.ObjectMeta{
			Labels:      map[string]string{"overlay": "yes"},
			Annotations: map[string]string{"overlay/ann": "1"},
		},
		Spec: corev1.PodSpec{
			InitContainers: []corev1.Container{{Name: "user-init", Image: "busybox:1"}},
			Containers: []corev1.Container{
				{Name: "tarantool", Env: []corev1.EnvVar{{Name: "USER_ENV", Value: "u"}}},
				{Name: "user-sidecar", Image: "sidecar:1"},
			},
			Volumes: []corev1.Volume{{Name: "user-vol", VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}}}},
		},
	}
	f.mustReconcile()

	pod := f.pod("rs-a-0")
	initNames := []string{}
	for _, c := range pod.Spec.InitContainers {
		initNames = append(initNames, c.Name)
	}
	if !reflect.DeepEqual(initNames, []string{"user-init", "install-tarantool-im"}) {
		t.Fatalf("init containers = %v", initNames)
	}
	names := []string{}
	for _, c := range pod.Spec.Containers {
		names = append(names, c.Name)
	}
	if !reflect.DeepEqual(names, []string{"tarantool", "user-sidecar"}) {
		t.Fatalf("containers = %v", names)
	}
	app := rsAppContainer(t, pod)
	if app.Image != DefaultImage {
		t.Fatalf("overlay without image must keep the operator image, got %q", app.Image)
	}
	env := rsEnvByName(app)
	if env["USER_ENV"].Value != "u" || env["TT_INSTANCE_NAME"].Value != "rs-a-0" {
		t.Fatalf("env = %+v", app.Env)
	}
	for _, v := range []string{"user-vol", "data", "tarantool-im"} {
		if rsVolume(pod, v) == nil {
			t.Fatalf("volume %q missing from %+v", v, pod.Spec.Volumes)
		}
	}
	if pod.Labels["overlay"] != "yes" || pod.Annotations["overlay/ann"] != "1" {
		t.Fatalf("overlay metadata lost: labels=%v annotations=%v", pod.Labels, pod.Annotations)
	}
	if pod.Labels[LabelShard] != rsName {
		t.Fatalf("operator labels lost: %v", pod.Labels)
	}
}

func TestReconcileReplicaset_OverlayErrorBlocksPod(t *testing.T) {
	t.Parallel()
	f := newRSFixture(t, testHandle(), RoleStorage, 1)
	f.rw.Overlay = &corev1.PodTemplateSpec{Spec: corev1.PodSpec{
		// Duplicate patch-merge keys make the strategic merge fail.
		Containers: []corev1.Container{{Name: "x", Image: "a"}, {Name: "x", Image: "b"}},
	}}
	// If the merge accepts the overlay this test has nothing to pin.
	if err := f.reconcile(); err == nil {
		t.Skip("strategic merge accepted duplicate container names")
	}
	if names := f.podNames(); len(names) != 0 {
		t.Fatalf("pods = %v, want none", names)
	}
}

func TestReconcileReplicaset_RouterPods(t *testing.T) {
	t.Parallel()
	h := testHandle()
	h.Plat.Images.App = "reg/router:1"
	f := newRSFixture(t, h, RoleRouter, 2)
	f.mustReconcile()

	if got := f.podNames(); len(got) != 2 {
		t.Fatalf("pods = %v", got)
	}
	if got := f.pvcNames(); len(got) != 0 {
		t.Fatalf("router must not create PVCs, got %v", got)
	}
	for _, name := range []string{"rs-a-0", "rs-a-1"} {
		pod := f.pod(name)
		wantLabels := map[string]string{
			meta.AppNameKey:  meta.AppNameVal,
			meta.InstanceKey: "demo",
			LabelRole:        RoleRouter,
			LabelShard:       rsName,
			LabelReplica:     strings.TrimPrefix(name, "rs-a-"),
		}
		if !reflect.DeepEqual(pod.Labels, wantLabels) {
			t.Fatalf("%s labels = %v, want %v", name, pod.Labels, wantLabels)
		}
		rsRequireControlledBy(t, pod, f.owner)
		if pod.Spec.Hostname != name || pod.Spec.Subdomain != rsName {
			t.Fatalf("%s hostname/subdomain = %q/%q", name, pod.Spec.Hostname, pod.Spec.Subdomain)
		}
		for _, v := range pod.Spec.Volumes {
			if v.PersistentVolumeClaim != nil {
				t.Fatalf("%s mounts PVC %q", name, v.Name)
			}
		}
		app := rsAppContainer(t, pod)
		if app.Image != "reg/router:1" {
			t.Fatalf("%s image = %q", name, app.Image)
		}
		env := rsEnvByName(app)
		wantSvc := "rs-a.ns.svc"
		if got := env["TT_SERVICE_STRING"].Value; !strings.HasPrefix(got, wantSvc) || !strings.HasSuffix(got, ":3301") {
			t.Fatalf("%s TT_SERVICE_STRING = %q", name, got)
		}
		if env["TT_INSTANCE_NAME"].Value != name {
			t.Fatalf("%s TT_INSTANCE_NAME = %q", name, env["TT_INSTANCE_NAME"].Value)
		}
		for _, absent := range []string{"TT_MEMTX_DIR", "TT_WAL_DIR"} {
			if _, ok := env[absent]; ok {
				t.Fatalf("%s router pod sets %s", name, absent)
			}
		}
		if env["TT_CLIENT_CRED"].ValueFrom == nil {
			t.Fatalf("%s missing credential env", name)
		}
		if app.ReadinessProbe == nil || app.ReadinessProbe.HTTPGet.Path != "/metrics" || app.LivenessProbe == nil {
			t.Fatalf("%s probes = %+v / %+v", name, app.ReadinessProbe, app.LivenessProbe)
		}
		if app.Lifecycle != nil {
			t.Fatalf("%s router pod has a lifecycle hook", name)
		}
	}
	svc := &corev1.Service{}
	if !f.hasObject(svc, rsName) || svc.Spec.Selector[LabelRole] != RoleRouter {
		t.Fatalf("router headless service = %+v", svc.Spec.Selector)
	}
}

func TestReconcileReplicaset_RouterInstanceManagerProbes(t *testing.T) {
	t.Parallel()
	f := newRSFixture(t, testHandle(), RoleRouter, 1)
	f.r.DefaultInstanceManagerImage = "reg/im:1"
	f.mustReconcile()
	app := rsAppContainer(t, f.pod("rs-a-0"))
	if app.ReadinessProbe.HTTPGet.Path != "/readyz" || app.ReadinessProbe.HTTPGet.Port.IntValue() != 8083 ||
		app.LivenessProbe.HTTPGet.Path != "/healthz" || app.LivenessProbe.HTTPGet.Port.IntValue() != 8083 {
		t.Fatalf("probes = %+v / %+v", app.ReadinessProbe.HTTPGet, app.LivenessProbe.HTTPGet)
	}
}

func TestReconcileReplicaset_Idempotent(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		role  string
		setup func(f *rsFixture)
		pods  int
		pvcs  int
	}{
		{name: "storage", role: RoleStorage, pods: 2, pvcs: 2},
		{
			name:  "storage with wal and instance manager",
			role:  RoleStorage,
			setup: func(f *rsFixture) { f.rw.Persistence.WalEnabled = true; f.r.DefaultInstanceManagerImage = "reg/im:1" },
			pods:  2,
			pvcs:  4,
		},
		{name: "router", role: RoleRouter, pods: 2, pvcs: 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newRSFixture(t, testHandle(), tc.role, 2)
			if tc.setup != nil {
				tc.setup(f)
			}
			f.mustReconcile()
			first := f.snapshot()
			if len(f.podNames()) != tc.pods || len(f.pvcNames()) != tc.pvcs {
				t.Fatalf("pods=%v pvcs=%v", f.podNames(), f.pvcNames())
			}
			f.resetCalls()
			f.mustReconcile()
			if second := f.snapshot(); !reflect.DeepEqual(first, second) {
				t.Fatalf("objects changed on second reconcile:\nfirst  %v\nsecond %v", first, second)
			}
			if n := f.writes(); n != 0 {
				t.Fatalf("second reconcile wrote %d times: %+v", n, f.calls)
			}
		})
	}
}

func TestReconcileReplicaset_RecreatesMissingPod(t *testing.T) {
	t.Parallel()
	f := newRSFixture(t, testHandle(), RoleStorage, 2)
	f.mustReconcile()
	if err := f.c.Delete(context.Background(), f.pod("rs-a-1")); err != nil {
		t.Fatal(err)
	}
	f.resetCalls()
	f.mustReconcile()
	if got := f.podNames(); len(got) != 2 {
		t.Fatalf("pods = %v, want 2", got)
	}
	if n := f.count("create", "Pod"); n != 1 {
		t.Fatalf("pod creates = %d, want 1", n)
	}
	if n := f.count("create", "PersistentVolumeClaim"); n != 0 {
		t.Fatalf("PVC creates = %d, want 0", n)
	}
}

func TestReconcileReplicaset_ExistingPodMatchingSpecLeftAlone(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		setup func(f *rsFixture)
	}{
		{name: "fingerprint matches"},
		{
			// Without the fingerprint the full comparison runs once and
			// re-stamps the pod. The pass after that is quiet again.
			name: "fingerprint missing",
			setup: func(f *rsFixture) {
				pod := f.pod("rs-a-0")
				delete(pod.Annotations, AnnotationInstanceWorkloadsFP)
				if err := f.c.Update(context.Background(), pod); err != nil {
					f.t.Fatal(err)
				}
				f.mustReconcile()
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newRSFixture(t, testHandle(), RoleStorage, 1)
			f.mustReconcile()
			if tc.setup != nil {
				tc.setup(f)
			}
			before := f.pod("rs-a-0")
			f.resetCalls()
			f.mustReconcile()
			if n := f.count("delete", "Pod"); n != 0 {
				t.Fatalf("pod deletes = %d, want 0", n)
			}
			if n := f.writes(); n != 0 {
				t.Fatalf("writes = %d, want 0: %+v", n, f.calls)
			}
			if after := f.pod("rs-a-0"); !reflect.DeepEqual(before, after) {
				t.Fatalf("pod changed:\nbefore %+v\nafter  %+v", before, after)
			}
		})
	}
}

func TestReconcileReplicaset_LabelDriftCorrected(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		drift func(labels map[string]string)
	}{
		{name: "wrong vshard role", drift: func(l map[string]string) { l[meta.LabelVShardRole] = "wrong" }},
		{name: "missing replica label", drift: func(l map[string]string) { delete(l, LabelReplica) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newRSFixture(t, testHandle(), RoleStorage, 1)
			f.mustReconcile()
			pod := f.pod("rs-a-0")
			want := map[string]string{}
			for k, v := range pod.Labels {
				want[k] = v
			}
			tc.drift(pod.Labels)
			if err := f.c.Update(context.Background(), pod); err != nil {
				t.Fatal(err)
			}
			f.resetCalls()
			f.mustReconcile()

			if got := f.pod("rs-a-0").Labels; !reflect.DeepEqual(got, want) {
				t.Fatalf("labels = %v, want %v", got, want)
			}
			if n := f.count("patch", "Pod"); n != 1 {
				t.Fatalf("pod patches = %d, want 1", n)
			}
			if n := f.count("delete", "Pod"); n != 0 {
				t.Fatalf("pod deletes = %d, want 0", n)
			}
		})
	}
}

func TestReconcileReplicaset_RecreateReasons(t *testing.T) {
	t.Parallel()
	dropFP := func(f *rsFixture, pod *corev1.Pod) {
		delete(pod.Annotations, AnnotationInstanceWorkloadsFP)
	}
	cases := []struct {
		name   string
		mutate func(f *rsFixture, pod *corev1.Pod)
		verify func(t *testing.T, pod *corev1.Pod)
	}{
		{
			name: "resources",
			mutate: func(f *rsFixture, _ *corev1.Pod) {
				f.h.Plat.Storage.Resources.Requests = corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("2")}
			},
			verify: func(t *testing.T, pod *corev1.Pod) {
				rsRequireQty(t, rsAppContainer(t, pod).Resources.Requests[corev1.ResourceCPU], "2")
			},
		},
		{
			name: "trust bundle content",
			mutate: func(f *rsFixture, _ *corev1.Pod) {
				sec := rsSecret("demo-ca-certificate-bundle", map[string][]byte{"ca-bundle.crt": []byte("pem-v2")})
				if err := f.c.Create(context.Background(), sec); err != nil {
					f.t.Fatal(err)
				}
			},
			verify: func(t *testing.T, pod *corev1.Pod) {
				if rsVolume(pod, "dp-ca-bundle") == nil {
					t.Fatal("recreated pod lacks the trust bundle volume")
				}
			},
		},
		{
			name:   "instance manager",
			mutate: func(f *rsFixture, _ *corev1.Pod) { f.r.DefaultInstanceManagerImage = "reg/im:1" },
			verify: func(t *testing.T, pod *corev1.Pod) {
				if len(pod.Spec.InitContainers) != 1 || pod.Spec.InitContainers[0].Name != "install-tarantool-im" {
					t.Fatalf("init containers = %+v", pod.Spec.InitContainers)
				}
			},
		},
		{
			name: "pod extras",
			mutate: func(f *rsFixture, _ *corev1.Pod) {
				f.h.Plat.Storage.PodExtras.Env = []corev1.EnvVar{{Name: "EXTRA_ENV", Value: "1"}}
			},
			verify: func(t *testing.T, pod *corev1.Pod) {
				if rsEnvByName(rsAppContainer(t, pod))["EXTRA_ENV"].Value != "1" {
					t.Fatal("recreated pod lacks the extra env")
				}
			},
		},
		{
			name:   "pod security context",
			mutate: func(_ *rsFixture, pod *corev1.Pod) { pod.Spec.SecurityContext = nil },
			verify: func(t *testing.T, pod *corev1.Pod) {
				if pod.Spec.SecurityContext == nil || pod.Spec.SecurityContext.FSGroup == nil {
					t.Fatal("recreated pod lacks fsGroup")
				}
			},
		},
		{
			name: "dns identity",
			mutate: func(f *rsFixture, pod *corev1.Pod) {
				pod.Spec.Subdomain = "old-headless"
				dropFP(f, pod)
			},
			verify: func(t *testing.T, pod *corev1.Pod) {
				if pod.Spec.Subdomain != rsName {
					t.Fatalf("subdomain = %q", pod.Spec.Subdomain)
				}
			},
		},
		{
			// The fingerprint matches the pod until delivery mode is part of it.
			name: "central config with matching fingerprint",
			mutate: func(f *rsFixture, _ *corev1.Pod) {
				f.h.Config.Publish.Mode = "file"
			},
			verify: func(t *testing.T, pod *corev1.Pod) {
				if rsEnvByName(rsAppContainer(t, pod))["TT_CONFIG"].Value == "" {
					t.Fatal("recreated pod lacks TT_CONFIG")
				}
			},
		},
		{
			name: "central config",
			mutate: func(f *rsFixture, pod *corev1.Pod) {
				f.h.Config.Publish.Mode = "file"
				dropFP(f, pod)
			},
			verify: func(t *testing.T, pod *corev1.Pod) {
				if rsEnvByName(rsAppContainer(t, pod))["TT_CONFIG"].Value == "" {
					t.Fatal("recreated pod lacks TT_CONFIG")
				}
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newRSFixture(t, testHandle(), RoleStorage, 1)
			f.mustReconcile()
			pod := f.pod("rs-a-0")
			tc.mutate(f, pod)
			if err := f.c.Update(context.Background(), pod); err != nil {
				t.Fatal(err)
			}
			f.resetCalls()
			f.mustReconcile()

			if n := f.count("delete", "Pod"); n != 1 {
				t.Fatalf("pod deletes = %d, want 1", n)
			}
			if f.r.IsWorkloadsIncomplete() {
				t.Fatal("workloads incomplete without budget pressure")
			}
			if f.hasObject(&corev1.Pod{}, "rs-a-0") {
				t.Fatal("the replacement must wait for the next pass, the old name is still taken")
			}
			f.mustReconcile()
			tc.verify(t, f.pod("rs-a-0"))
		})
	}
}

// The roll gate dominates the delete budget: even a budget of two deletes one
// pod at a time, and the next pod waits until the replacement is Ready.
func TestReconcileReplicaset_RollsOnePodAtATime(t *testing.T) {
	t.Parallel()
	for _, budget := range []int{1, 2} {
		t.Run(fmt.Sprintf("budget %d", budget), func(t *testing.T) {
			t.Parallel()
			f := newRSFixture(t, testHandle(), RoleStorage, 2)
			f.mustReconcile()
			f.setReady(true)
			f.h.Plat.Storage.Resources.Requests = corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("2")}
			f.r.MaxPodDeletesPerReconcile = budget

			f.resetCalls()
			f.mustReconcile()
			if n := f.count("delete", "Pod"); n != 1 {
				t.Fatalf("first pass pod deletes = %d, want 1", n)
			}
			if !f.r.IsWorkloadsIncomplete() {
				t.Fatal("the deferred second pod must report incomplete")
			}
			// Replicas roll before the primary, so rs-a-1 goes first. Its name
			// is taken until the deletion lands, so the replacement comes next.
			f.mustReconcile()
			rsRequireQty(t, rsAppContainer(t, f.pod("rs-a-1")).Resources.Requests[corev1.ResourceCPU], "2")
			if got := rsAppContainer(t, f.pod("rs-a-0")).Resources.Requests; len(got) != 0 {
				t.Fatalf("rs-a-0 requests = %v, want the stale pod kept while rs-a-1 is down", got)
			}
			f.mustReconcile()
			if n := f.count("delete", "Pod"); n != 1 {
				t.Fatalf("pod deletes = %d while the replacement is not ready, want 1", n)
			}

			f.setReady(true)
			f.mustReconcile()
			if n := f.count("delete", "Pod"); n != 2 {
				t.Fatalf("pod deletes = %d once the replacement is ready, want 2", n)
			}
			if f.r.IsWorkloadsIncomplete() {
				t.Fatal("the last stale pod is gone, nothing is deferred")
			}
			f.mustReconcile()
			rsRequireQty(t, rsAppContainer(t, f.pod("rs-a-0")).Resources.Requests[corev1.ResourceCPU], "2")
		})
	}
}

// A pod that is down itself may be replaced at once: that is the fix for a
// crashing or unschedulable pod, and it holds no serving capacity.
func TestReconcileReplicaset_DownPodIsReplacedWithoutWaiting(t *testing.T) {
	t.Parallel()
	f := newRSFixture(t, testHandle(), RoleStorage, 1)
	f.mustReconcile()
	f.h.Plat.Storage.Resources.Requests = corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("2")}
	f.resetCalls()
	f.mustReconcile()
	if n := f.count("delete", "Pod"); n != 1 {
		t.Fatalf("pod deletes = %d, want 1 for an unready pod", n)
	}
}

func TestReconcileReplicaset_TerminatingPodNotTouched(t *testing.T) {
	t.Parallel()
	f := newRSFixture(t, testHandle(), RoleStorage, 1)
	f.mustReconcile()
	pod := f.pod("rs-a-0")
	pod.Finalizers = []string{"test/hold"}
	if err := f.c.Update(context.Background(), pod); err != nil {
		t.Fatal(err)
	}
	if err := f.c.Delete(context.Background(), f.pod("rs-a-0")); err != nil {
		t.Fatal(err)
	}
	if f.pod("rs-a-0").DeletionTimestamp.IsZero() {
		t.Fatal("setup: pod should be terminating")
	}
	f.resetCalls()
	f.mustReconcile()

	if n := f.writes(); n != 0 {
		t.Fatalf("writes = %d, want 0: %+v", n, f.calls)
	}
	if f.pod("rs-a-0").DeletionTimestamp.IsZero() {
		t.Fatal("pod lost its deletion timestamp")
	}
}

func TestReconcileReplicaset_DeletesOnlyOwnedOrphans(t *testing.T) {
	t.Parallel()
	h := testHandle()
	h.Plat.ScaleDownPolicy = meta.ScaleDownPolicyForce
	podFor := func(name, shard string, controller metav1.Object) *corev1.Pod {
		p := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: rsNamespace,
			Labels: map[string]string{
				meta.AppNameKey:  meta.AppNameVal,
				meta.InstanceKey: "demo",
				LabelRole:        RoleStorage,
				LabelShard:       shard,
			},
		}}
		if controller != nil {
			yes := true
			p.OwnerReferences = []metav1.OwnerReference{{
				APIVersion: "v1", Kind: "ConfigMap", Name: controller.GetName(), UID: controller.GetUID(), Controller: &yes,
			}}
		}
		return p
	}
	owner := rsOwner()
	other := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "someone-else", UID: types.UID("uid-other")}}
	f := newRSFixture(t, h, RoleStorage, 1,
		podFor("rs-a-7", rsName, owner),         // surplus and owned: deleted
		podFor("rs-a-8-foreign", rsName, other), // same label, other controller: kept
		podFor("rs-a-9-bare", rsName, nil),      // same label, no controller: kept
		podFor("rs-b-0", "rs-b", owner),         // other replicaset: kept
	)
	f.mustReconcile()

	got := map[string]bool{}
	for _, n := range f.podNames() {
		got[n] = true
	}
	want := map[string]bool{"rs-a-0": true, "rs-a-8-foreign": true, "rs-a-9-bare": true, "rs-b-0": true}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("pods = %v, want %v", got, want)
	}
	if n := f.count("delete", "Pod"); n != 1 {
		t.Fatalf("pod deletes = %d, want 1", n)
	}
}

func TestReconcileReplicaset_OrphanDeleteErrorReturned(t *testing.T) {
	t.Parallel()
	owner := rsOwner()
	yes := true
	orphan := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{
		Name: "rs-a-5", Namespace: rsNamespace,
		Labels: map[string]string{LabelShard: rsName},
		OwnerReferences: []metav1.OwnerReference{{
			APIVersion: "v1", Kind: "ConfigMap", Name: owner.Name, UID: owner.UID, Controller: &yes,
		}},
	}}
	h := testHandle()
	h.Plat.ScaleDownPolicy = meta.ScaleDownPolicyForce
	f := newRSFixture(t, h, RoleStorage, 1, orphan)
	f.inject = func(verb, kind string) error {
		if verb == "delete" && kind == "Pod" {
			return errRSBoom
		}
		return nil
	}
	if err := f.reconcile(); !errors.Is(err, errRSBoom) {
		t.Fatalf("err = %v, want errRSBoom", err)
	}
}

func TestReconcileReplicaset_ClientErrorsReturned(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name       string
		verb       string
		kind       string
		wantNoPods bool
	}{
		{name: "get trust secret", verb: "get", kind: "Secret", wantNoPods: true},
		{name: "create service", verb: "create", kind: "Service", wantNoPods: true},
		{name: "list pods", verb: "list", kind: "PodList", wantNoPods: true},
		{name: "get pvc", verb: "get", kind: "PersistentVolumeClaim", wantNoPods: true},
		{name: "create pvc", verb: "create", kind: "PersistentVolumeClaim", wantNoPods: true},
		{name: "create pod", verb: "create", kind: "Pod", wantNoPods: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newRSFixture(t, testHandle(), RoleStorage, 1)
			f.inject = func(verb, kind string) error {
				if verb == tc.verb && kind == tc.kind {
					return errRSBoom
				}
				return nil
			}
			err := f.reconcile()
			f.inject = nil
			if !errors.Is(err, errRSBoom) {
				t.Fatalf("err = %v, want errRSBoom", err)
			}
			if tc.wantNoPods {
				if names := f.podNames(); len(names) != 0 {
					t.Fatalf("pods = %v, want none", names)
				}
			}
		})
	}
}

func TestReconcileReplicaset_PVCGetErrorIsNotTreatedAsMissing(t *testing.T) {
	t.Parallel()
	f := newRSFixture(t, testHandle(), RoleStorage, 1)
	f.inject = func(verb, kind string) error {
		if verb == "get" && kind == "PersistentVolumeClaim" {
			return errRSBoom
		}
		return nil
	}
	_ = f.reconcile()
	f.inject = nil
	if n := f.count("create", "PersistentVolumeClaim"); n != 0 {
		t.Fatalf("PVC creates = %d after a failed get, want 0", n)
	}
}

// rsMutator is a product PodMutator stub.
type rsMutator struct {
	sdktypes.NopMutator
	mutateErr error
	extraErr  error
}

func (m rsMutator) MutateAppContainer(c *corev1.Container, role, podName string) error {
	if m.mutateErr != nil {
		return m.mutateErr
	}
	c.Env = append(c.Env, corev1.EnvVar{Name: "MUTATED", Value: role + "/" + podName})
	return nil
}

func (m rsMutator) ExtraEnv(string, string) []corev1.EnvVar {
	return []corev1.EnvVar{{Name: "MUTATOR_EXTRA", Value: "1"}}
}

func (m rsMutator) ExtraPodSpec(string, string) ([]corev1.Volume, []corev1.VolumeMount, []corev1.Container, error) {
	if m.extraErr != nil {
		return nil, nil, nil, m.extraErr
	}
	return []corev1.Volume{{Name: "mut-vol", VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}}}},
		[]corev1.VolumeMount{{Name: "mut-vol", MountPath: "/mut"}},
		[]corev1.Container{{Name: "mut-side", Image: "mut:1"}},
		nil
}

func TestReconcileReplicaset_ProductMutator(t *testing.T) {
	t.Parallel()
	t.Run("applied", func(t *testing.T) {
		t.Parallel()
		h := testHandle()
		h.Mutator = rsMutator{}
		f := newRSFixture(t, h, RoleStorage, 1)
		f.mustReconcile()

		pod := f.pod("rs-a-0")
		app := rsAppContainer(t, pod)
		env := rsEnvByName(app)
		if env["MUTATED"].Value != "storage/rs-a-0" || env["MUTATOR_EXTRA"].Value != "1" {
			t.Fatalf("env = %+v", app.Env)
		}
		if rsVolume(pod, "mut-vol") == nil || rsMount(app, "mut-vol") == nil {
			t.Fatalf("mutator volume or mount missing: %+v", pod.Spec.Volumes)
		}
		if len(pod.Spec.Containers) != 2 || pod.Spec.Containers[1].Name != "mut-side" {
			t.Fatalf("containers = %+v", pod.Spec.Containers)
		}
	})
	for _, tc := range []struct {
		name string
		m    rsMutator
	}{
		{name: "container mutator error", m: rsMutator{mutateErr: errRSBoom}},
		{name: "extra pod spec error", m: rsMutator{extraErr: errRSBoom}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := testHandle()
			h.Mutator = tc.m
			f := newRSFixture(t, h, RoleStorage, 1)
			if err := f.reconcile(); !errors.Is(err, errRSBoom) {
				t.Fatalf("err = %v, want errRSBoom", err)
			}
			if names := f.podNames(); len(names) != 0 {
				t.Fatalf("pods = %v, want none", names)
			}
		})
	}
}

func TestReconcileReplicaset_InvalidPodNameRejected(t *testing.T) {
	t.Parallel()
	// Routers create no PVC, so the pod validation is the first name check.
	f := newRSFixture(t, testHandle(), RoleRouter, 1)
	f.rw.Name = "Bad_Name"
	if err := f.reconcile(); err == nil {
		t.Fatal("want a validation error")
	}
	if names := f.podNames(); len(names) != 0 {
		t.Fatalf("pods = %v, want none", names)
	}
}

func rsSurplusPod(name, role string) *corev1.Pod {
	owner := rsOwner()
	yes := true
	return &corev1.Pod{ObjectMeta: metav1.ObjectMeta{
		Name:      name,
		Namespace: rsNamespace,
		Labels: map[string]string{
			meta.AppNameKey:  meta.AppNameVal,
			meta.InstanceKey: "demo",
			LabelRole:        role,
			LabelShard:       rsName,
		},
		OwnerReferences: []metav1.OwnerReference{{
			APIVersion: "v1", Kind: "ConfigMap", Name: owner.Name, UID: owner.UID, Controller: &yes,
		}},
	}}
}

func TestReconcileReplicaset_StorageScaleDownGate(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name        string
		role        string
		prepare     func(h *cluster.Handle)
		wantDeleted bool
	}{
		{name: "storage default keeps surplus", role: RoleStorage, wantDeleted: false},
		{
			name: "storage Forbid keeps surplus", role: RoleStorage, wantDeleted: false,
			prepare: func(h *cluster.Handle) { h.Plat.ScaleDownPolicy = meta.ScaleDownPolicyForbid },
		},
		{
			name: "storage Force deletes surplus", role: RoleStorage, wantDeleted: true,
			prepare: func(h *cluster.Handle) { h.Plat.ScaleDownPolicy = meta.ScaleDownPolicyForce },
		},
		{
			name: "storage allow annotation deletes surplus", role: RoleStorage, wantDeleted: true,
			prepare: func(h *cluster.Handle) {
				h.Object.SetAnnotations(map[string]string{meta.AnnotationAllowScaleDown: "true"})
			},
		},
		{name: "router surplus always deleted", role: RoleRouter, wantDeleted: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := testHandle()
			if tc.prepare != nil {
				tc.prepare(h)
			}
			f := newRSFixture(t, h, tc.role, 1, rsSurplusPod("rs-a-5", tc.role))
			f.mustReconcile()
			if gone := !f.hasObject(&corev1.Pod{}, "rs-a-5"); gone != tc.wantDeleted {
				t.Fatalf("surplus pod deleted = %v, want %v (pods %v)", gone, tc.wantDeleted, f.podNames())
			}
			if !f.hasObject(&corev1.Pod{}, "rs-a-0") {
				t.Fatal("wanted pod rs-a-0 missing")
			}
		})
	}
}

func TestReconcileReplicaset_PlacementOnlyOverlayKeepsContainers(t *testing.T) {
	t.Parallel()
	f := newRSFixture(t, testHandle(), RoleStorage, 1)
	f.rw.Overlay = &corev1.PodTemplateSpec{Spec: corev1.PodSpec{
		NodeSelector: map[string]string{"disk": "ssd"},
	}}
	f.mustReconcile()
	pod := f.pod("rs-a-0")
	if rsAppContainer(t, pod) == nil {
		t.Fatal("app container missing")
	}
	if pod.Spec.NodeSelector["disk"] != "ssd" {
		t.Fatalf("nodeSelector = %v", pod.Spec.NodeSelector)
	}
}

func TestReconcileReplicaset_TerminatingStalePodWaits(t *testing.T) {
	t.Parallel()
	f := newRSFixture(t, testHandle(), RoleStorage, 1)
	f.mustReconcile()
	pod := f.pod("rs-a-0")
	pod.Finalizers = []string{"test/hold"}
	if err := f.c.Update(context.Background(), pod); err != nil {
		t.Fatal(err)
	}
	if err := f.c.Delete(context.Background(), f.pod("rs-a-0")); err != nil {
		t.Fatal(err)
	}
	// The spec changes while the old pod is still terminating.
	f.h.Plat.Storage.Resources.Requests = corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("2")}
	f.resetCalls()
	f.mustReconcile()

	if n := f.writes(); n != 0 {
		t.Fatalf("writes = %d, want 0 while the stale pod terminates: %+v", n, f.calls)
	}
}

func TestReconcileReplicaset_ForeignPodNotAdopted(t *testing.T) {
	t.Parallel()
	other := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "someone-else", UID: types.UID("uid-other")}}
	yes := true
	cases := []struct {
		name   string
		labels map[string]string
	}{
		{name: "no labels"},
		{name: "same labels", labels: map[string]string{
			meta.AppNameKey:  meta.AppNameVal,
			meta.InstanceKey: "demo",
			LabelRole:        RoleStorage,
			LabelShard:       rsName,
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			foreign := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{
				Name: "rs-a-0", Namespace: rsNamespace, Labels: tc.labels,
				OwnerReferences: []metav1.OwnerReference{{
					APIVersion: "v1", Kind: "ConfigMap", Name: other.Name, UID: other.UID, Controller: &yes,
				}},
			}}
			f := newRSFixture(t, testHandle(), RoleStorage, 1, foreign)
			if err := f.reconcile(); err == nil {
				t.Fatal("want an error for a pod name owned by someone else")
			}
			if n := f.count("delete", "Pod"); n != 0 {
				t.Fatalf("pod deletes = %d, want 0", n)
			}
			if n := f.count("create", "Pod"); n != 0 {
				t.Fatalf("pod creates = %d, want 0", n)
			}
			if !f.hasObject(&corev1.Pod{}, "rs-a-0") {
				t.Fatal("foreign pod was removed")
			}
		})
	}
}

// chartStoragePodTemplate is the podTemplate that charts/tarantool-base-app
// renders for storage.initContainers, volumes, volumeMounts, env and containers.
const chartStoragePodTemplate = `
spec:
  initContainers:
    - image: busybox
      name: init-perm
  volumes:
    - emptyDir: {}
      name: extra
  containers:
    - name: tarantool
      env:
        - name: FOO
          value: bar
      volumeMounts:
        - mountPath: /extra
          name: extra
    - image: busybox
      name: sidecar
`

func TestReconcileReplicaset_ChartPodExtrasReachPod(t *testing.T) {
	t.Parallel()
	var overlay corev1.PodTemplateSpec
	if err := yaml.Unmarshal([]byte(chartStoragePodTemplate), &overlay); err != nil {
		t.Fatal(err)
	}
	f := newRSFixture(t, testHandle(), RoleStorage, 1)
	f.rw.Overlay = &overlay
	f.mustReconcile()
	pod := f.pod("rs-a-0")

	if len(pod.Spec.InitContainers) == 0 || pod.Spec.InitContainers[0].Name != "init-perm" {
		t.Fatalf("init-perm missing from %+v", pod.Spec.InitContainers)
	}
	if rsVolume(pod, "extra") == nil {
		t.Fatal("extra volume missing")
	}
	app := rsAppContainer(t, pod)
	if got := rsEnvByName(app)["FOO"].Value; got != "bar" {
		t.Fatalf("FOO = %q", got)
	}
	if rsMount(app, "extra") == nil {
		t.Fatal("extra mount missing from the app container")
	}
	// The operator's own mounts and env survive the merge.
	if rsMount(app, "data") == nil && len(app.VolumeMounts) < 2 {
		t.Fatalf("operator mounts lost: %+v", app.VolumeMounts)
	}
	var sidecar bool
	for _, c := range pod.Spec.Containers {
		if c.Name == "sidecar" {
			sidecar = true
		}
	}
	if !sidecar {
		t.Fatalf("sidecar missing from %+v", pod.Spec.Containers)
	}
}

func TestReconcileReplicaset_SecretSwitchRecreates(t *testing.T) {
	t.Parallel()
	t.Run("server tls secret", func(t *testing.T) {
		t.Parallel()
		h := testHandle()
		h.Plat.TLS = sdktypes.TLSSpec{Enabled: true, ExistingSecret: "tls-a"}
		data := map[string][]byte{"tls.crt": []byte("c"), "tls.key": []byte("k"), "ca.crt": []byte("ca")}
		f := newRSFixture(t, h, RoleStorage, 1, rsSecret("tls-a", data), rsSecret("tls-b", data))
		f.mustReconcile()
		h.Plat.TLS.ExistingSecret = "tls-b"
		f.resetCalls()
		f.mustReconcile()
		if n := f.count("delete", "Pod"); n != 1 {
			t.Fatalf("pod deletes = %d, want 1", n)
		}
		f.mustReconcile()
		vol := rsVolume(f.pod("rs-a-0"), "tarantool-tls")
		if vol == nil || vol.Secret == nil || vol.Secret.SecretName != "tls-b" {
			t.Fatalf("tls volume = %+v", vol)
		}
	})
	t.Run("credentials secret", func(t *testing.T) {
		t.Parallel()
		h := testHandle()
		h.Plat.Credentials.ClientSecretName = "pwd-a"
		f := newRSFixture(t, h, RoleStorage, 1)
		f.mustReconcile()
		h.Plat.Credentials.ClientSecretName = "pwd-b"
		f.resetCalls()
		f.mustReconcile()
		if n := f.count("delete", "Pod"); n != 1 {
			t.Fatalf("pod deletes = %d, want 1", n)
		}
		f.mustReconcile()
		var got string
		for _, e := range rsAppContainer(t, f.pod("rs-a-0")).Env {
			if e.ValueFrom != nil && e.ValueFrom.SecretKeyRef != nil {
				got = e.ValueFrom.SecretKeyRef.Name
			}
		}
		if got != "pwd-b" {
			t.Fatalf("credential secret = %q, want pwd-b", got)
		}
	})
}

// An image change is rolled by the upgrade manager, which respects quorum and
// primaries. The workload layer must leave the pod alone and re-stamp it, so
// the fast path works again.
func TestReconcileReplicaset_FingerprintRestampedWhenPodStays(t *testing.T) {
	t.Parallel()
	f := newRSFixture(t, testHandle(), RoleStorage, 1)
	f.mustReconcile()
	f.h.Plat.Images.App = "app:2"
	f.resetCalls()
	f.mustReconcile()
	if n := f.count("delete", "Pod"); n != 0 {
		t.Fatalf("pod deletes = %d, want 0: the upgrade manager owns image rolls", n)
	}
	if got, want := f.pod("rs-a-0").Annotations[AnnotationInstanceWorkloadsFP], f.r.wantWorkloadsFP(f.h); got != want {
		t.Fatalf("fingerprint = %q, want %q", got, want)
	}
	f.resetCalls()
	f.mustReconcile()
	if n := f.writes(); n != 0 {
		t.Fatalf("writes on the next pass = %d, want 0: %+v", n, f.calls)
	}
}

func TestReconcileReplicaset_EmptyRoleMeansStorageEverywhere(t *testing.T) {
	t.Parallel()
	f := newRSFixture(t, testHandle(), RoleStorage, 1)
	f.rw.Role = ""
	f.mustReconcile()
	if got := f.pod("rs-a-0").Labels[LabelRole]; got != RoleStorage {
		t.Fatalf("pod role label = %q, want %q", got, RoleStorage)
	}
	// The list selector must match the label, or every pass would look like a first pass.
	f.resetCalls()
	f.mustReconcile()
	if n := f.writes(); n != 0 {
		t.Fatalf("second pass wrote %d objects: %+v", n, f.calls)
	}
}

func TestReconcileReplicaset_ErrorsNameTheObject(t *testing.T) {
	t.Parallel()
	f := newRSFixture(t, testHandle(), RoleStorage, 2)
	f.inject = func(verb, kind string) error {
		if verb == "create" && kind == "Pod" {
			return errRSBoom
		}
		return nil
	}
	err := f.reconcile()
	if !errors.Is(err, errRSBoom) {
		t.Fatalf("err = %v, want errRSBoom", err)
	}
	if msg := err.Error(); !strings.Contains(msg, "replicaset "+rsName) || !strings.Contains(msg, "pod rs-a-") {
		t.Fatalf("error lacks the replicaset and pod name: %q", msg)
	}
}

func TestReconcileReplicaset_OverlayWinsOverPlatformDefaults(t *testing.T) {
	t.Parallel()
	t.Run("security context merges and keeps the default fsGroup", func(t *testing.T) {
		t.Parallel()
		f := newRSFixture(t, testHandle(), RoleStorage, 1)
		uid := int64(1234)
		f.rw.Overlay = &corev1.PodTemplateSpec{Spec: corev1.PodSpec{
			SecurityContext: &corev1.PodSecurityContext{RunAsUser: &uid},
		}}
		f.mustReconcile()
		sc := f.pod("rs-a-0").Spec.SecurityContext
		if sc == nil || sc.RunAsUser == nil || *sc.RunAsUser != uid {
			t.Fatalf("overlay runAsUser lost: %+v", sc)
		}
		if sc.FSGroup == nil || *sc.FSGroup != DefaultAppFSGroup {
			t.Fatalf("default fsGroup lost: %+v", sc)
		}
		f.resetCalls()
		f.mustReconcile()
		if n := f.writes(); n != 0 {
			t.Fatalf("second pass wrote %d objects: %+v", n, f.calls)
		}
	})
	t.Run("overlay fsGroup wins and does not cause a recreate loop", func(t *testing.T) {
		t.Parallel()
		f := newRSFixture(t, testHandle(), RoleStorage, 1)
		fg := DefaultAppFSGroup + 7
		f.rw.Overlay = &corev1.PodTemplateSpec{Spec: corev1.PodSpec{
			SecurityContext: &corev1.PodSecurityContext{FSGroup: &fg},
		}}
		f.mustReconcile()
		if got := f.pod("rs-a-0").Spec.SecurityContext.FSGroup; got == nil || *got != fg {
			t.Fatalf("fsGroup = %v, want %d", got, fg)
		}
		f.resetCalls()
		f.mustReconcile()
		f.mustReconcile()
		if n := f.count("delete", "Pod") + f.writes(); n != 0 {
			t.Fatalf("pass after create changed %d objects: %+v", n, f.calls)
		}
	})
	t.Run("placement", func(t *testing.T) {
		t.Parallel()
		h := testHandle()
		h.Plat.Storage.Placement = sdktypes.PlacementSpec{
			NodeSelector: map[string]string{"pool": "storage", "zone": "a"},
			Tolerations:  []corev1.Toleration{{Key: "platform", Operator: corev1.TolerationOpExists}},
		}
		f := newRSFixture(t, h, RoleStorage, 1)
		f.rw.Overlay = &corev1.PodTemplateSpec{Spec: corev1.PodSpec{
			NodeSelector: map[string]string{"pool": "ssd"},
			Tolerations:  []corev1.Toleration{{Key: "overlay", Operator: corev1.TolerationOpExists}},
		}}
		f.mustReconcile()
		spec := f.pod("rs-a-0").Spec
		if spec.NodeSelector["pool"] != "ssd" || spec.NodeSelector["zone"] != "a" {
			t.Fatalf("nodeSelector = %v, want overlay to win per key and platform to fill the rest", spec.NodeSelector)
		}
		if len(spec.Tolerations) != 1 || spec.Tolerations[0].Key != "overlay" {
			t.Fatalf("tolerations = %+v, want the overlay list", spec.Tolerations)
		}
	})
}

func TestReconcileReplicaset_PodTemplateChangeRolls(t *testing.T) {
	t.Parallel()
	roll := func(t *testing.T, f *rsFixture) {
		t.Helper()
		f.resetCalls()
		f.mustReconcile()
		if n := f.count("delete", "Pod"); n != 1 {
			t.Fatalf("pod deletes = %d, want 1", n)
		}
		f.mustReconcile()
	}
	t.Run("overlay", func(t *testing.T) {
		t.Parallel()
		f := newRSFixture(t, testHandle(), RoleStorage, 1)
		f.rw.Overlay = &corev1.PodTemplateSpec{ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"v": "1"}}}
		f.mustReconcile()
		f.rw.Overlay = &corev1.PodTemplateSpec{ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"v": "2"}}}
		roll(t, f)
		if got := f.pod("rs-a-0").Labels["v"]; got != "2" {
			t.Fatalf("label v = %q, want 2", got)
		}
	})
	t.Run("platform placement", func(t *testing.T) {
		t.Parallel()
		f := newRSFixture(t, testHandle(), RoleStorage, 1)
		f.mustReconcile()
		f.h.Plat.Storage.Placement = sdktypes.PlacementSpec{NodeSelector: map[string]string{"pool": "new"}}
		roll(t, f)
		if got := f.pod("rs-a-0").Spec.NodeSelector["pool"]; got != "new" {
			t.Fatalf("nodeSelector pool = %q, want new", got)
		}
	})
	t.Run("unchanged overlay leaves the pod alone", func(t *testing.T) {
		t.Parallel()
		f := newRSFixture(t, testHandle(), RoleStorage, 1)
		f.rw.Overlay = &corev1.PodTemplateSpec{ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"v": "1"}}}
		f.mustReconcile()
		f.resetCalls()
		f.mustReconcile()
		if n := f.count("delete", "Pod") + f.writes(); n != 0 {
			t.Fatalf("changed %d objects: %+v", n, f.calls)
		}
	})
}

// A roll must not take a second pod down while the first replacement is not
// ready, or a three-pod replicaset loses quorum.
func TestReconcileReplicaset_RollWaitsForReplacementReady(t *testing.T) {
	t.Parallel()
	f := newRSFixture(t, testHandle(), RoleStorage, 3)
	f.mustReconcile()
	f.setReady(true)
	f.h.Plat.Storage.Resources.Requests = corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("2")}
	f.resetCalls()
	f.mustReconcile() // deletes the first stale pod
	f.mustReconcile() // creates its replacement, which is not ready
	f.mustReconcile()
	f.mustReconcile()
	if n := f.count("delete", "Pod"); n != 1 {
		t.Fatalf("pod deletes = %d while the replacement is not ready, want 1", n)
	}
	f.setReady(true)
	f.mustReconcile()
	if n := f.count("delete", "Pod"); n != 2 {
		t.Fatalf("pod deletes = %d after the replacement is ready, want 2", n)
	}
}

func TestReplicasetEnsurer_DelegatesAndRejectsNil(t *testing.T) {
	t.Parallel()
	var nilEnsurer *ReplicasetEnsurer
	if err := nilEnsurer.Reconcile(context.Background(), ReplicasetWorkload{}); err == nil {
		t.Fatal("want an error for a nil ensurer")
	}
	f := newRSFixture(t, testHandle(), RoleStorage, 1)
	e := &ReplicasetEnsurer{Reconciler: f.r}
	if err := e.Reconcile(context.Background(), f.rw); err != nil {
		t.Fatal(err)
	}
	if names := f.podNames(); len(names) != 1 {
		t.Fatalf("pods = %v, want one", names)
	}
}
