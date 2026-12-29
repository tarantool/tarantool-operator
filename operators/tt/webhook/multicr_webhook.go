package webhook

import (
	"context"
	"net/http"

	admissionv1 "k8s.io/api/admission/v1"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	ttv2alpha1 "tarantool-operator/operators/tt/api/v2alpha1"
	ttvalidate "tarantool-operator/operators/tt/validate"
)

type TtClusterValidator struct {
	decoder admission.Decoder
}

func NewTtClusterValidator(decoder admission.Decoder) *TtClusterValidator {
	return &TtClusterValidator{decoder: decoder}
}

var _ admission.Handler = &TtClusterValidator{}

func (v *TtClusterValidator) Handle(_ context.Context, req admission.Request) admission.Response {
	obj := &ttv2alpha1.TtCluster{}
	if err := v.decoder.Decode(req, obj); err != nil {
		return admission.Errored(http.StatusBadRequest, err)
	}
	if err := ttvalidate.ValidateTtClusterSpec(obj.Spec); err != nil {
		return admission.Denied(err.Error())
	}
	if req.Operation == admissionv1.Update {
		old := &ttv2alpha1.TtCluster{}
		if err := v.decoder.DecodeRaw(req.OldObject, old); err != nil {
			return admission.Errored(http.StatusBadRequest, err)
		}
		if err := ttvalidate.ValidateTtClusterUpdate(old.Spec, obj.Spec); err != nil {
			return admission.Denied(err.Error())
		}
	}
	return admission.Allowed("")
}
