package webhook

import (
	"context"
	"net/http"
	"strings"

	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	tarantoolv1alpha1 "tarantool-operator/operators/tarantool/api/v1alpha1"
	"tarantool-operator/operators/tarantool/validate"
)

type TarantoolClusterValidator struct {
	decoder admission.Decoder
}

func NewTarantoolClusterValidator(decoder admission.Decoder) *TarantoolClusterValidator {
	return &TarantoolClusterValidator{decoder: decoder}
}

var _ admission.Handler = &TarantoolClusterValidator{}

func (v *TarantoolClusterValidator) Handle(ctx context.Context, req admission.Request) admission.Response {
	obj := &tarantoolv1alpha1.TarantoolCluster{}
	if err := v.decoder.Decode(req, obj); err != nil {
		return admission.Errored(http.StatusBadRequest, err)
	}
	tag := strings.TrimSpace(obj.Spec.Image.Tag)
	if err := validate.ValidateTarantoolClusterSpec(ctx, obj.Spec, tag); err != nil {
		return admission.Denied(err.Error())
	}
	return admission.Allowed("")
}
