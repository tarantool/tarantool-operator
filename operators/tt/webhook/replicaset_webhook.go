package webhook

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	ttv2alpha1 "tarantool-operator/operators/tt/api/v2alpha1"
)

// TtReplicasetValidator rejects replicasets whose TtCluster does not exist.
type TtReplicasetValidator struct {
	Client  client.Reader
	Decoder admission.Decoder
}

func NewTtReplicasetValidator(c client.Reader, dec admission.Decoder) *TtReplicasetValidator {
	return &TtReplicasetValidator{Client: c, Decoder: dec}
}

var _ admission.Handler = &TtReplicasetValidator{}

func (v *TtReplicasetValidator) Handle(ctx context.Context, req admission.Request) admission.Response {
	obj := &ttv2alpha1.TtReplicaset{}
	if err := v.Decoder.Decode(req, obj); err != nil {
		return admission.Errored(http.StatusBadRequest, err)
	}
	clusterName := strings.TrimSpace(obj.Spec.ClusterName)
	if clusterName == "" {
		return admission.Denied("spec.clusterName is required")
	}
	var cluster ttv2alpha1.TtCluster
	err := v.Client.Get(ctx, types.NamespacedName{Namespace: obj.Namespace, Name: clusterName}, &cluster)
	if err != nil {
		if apierrors.IsNotFound(err) {
			return admission.Denied(fmt.Sprintf("TtCluster %q not found", clusterName))
		}
		return admission.Errored(http.StatusInternalServerError, err)
	}
	return admission.Allowed("")
}
