package adapt

import (
	"strings"

	commonv1 "tarantool-operator/pkg/sdk/api/common/v1alpha1"
	sdktypes "tarantool-operator/pkg/sdk/types"
)

func mapManagedServices(plat *sdktypes.PlatformSpec, in MultiCRInput) {
	if plat == nil {
		return
	}
	plat.ManagedServices.RouterHeadless.Enabled = true
	plat.ManagedServices.StorageHeadless.Enabled = true
	for _, r := range in.Routers {
		if r == nil || r.Spec.Service == nil {
			continue
		}
		if !commonv1.ManagedServiceEnabled(r.Spec.Service, false) {
			continue
		}
		plat.ManagedServices.Router.Enabled = true
		plat.ManagedServices.Router.Type = commonv1.ManagedServiceType(r.Spec.Service)
		plat.ManagedServices.Router.Annotations = r.Spec.Service.Annotations
		break
	}
	mapScaleDownFromStorages(plat, in)
}

func mapScaleDownFromStorages(plat *sdktypes.PlatformSpec, in MultiCRInput) {
	if plat == nil || plat.ScaleDownPolicy != "" {
		return
	}
	for _, s := range in.Storages {
		if s == nil {
			continue
		}
		p := strings.TrimSpace(string(s.Spec.ScaleDownPolicy))
		if strings.EqualFold(p, "Force") {
			plat.ScaleDownPolicy = "Force"
			return
		}
	}
}
