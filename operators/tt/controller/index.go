package controller

import (
	"context"
	"strings"
	"time"

	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	ttv2alpha1 "tarantool-operator/operators/tt/api/v2alpha1"
)

// EnsureTtReplicasetClusterIndex registers TtReplicaset.spec.clusterName once per manager.
func EnsureTtReplicasetClusterIndex(ctx context.Context, mgr ctrl.Manager) error {
	var err error
	for attempt := 1; attempt <= 30; attempt++ {
		err = mgr.GetFieldIndexer().IndexField(ctx, &ttv2alpha1.TtReplicaset{}, ttClusterIndexName, func(obj client.Object) []string {
			rs, ok := obj.(*ttv2alpha1.TtReplicaset)
			if !ok {
				return nil
			}
			return []string{rs.Spec.ClusterName}
		})
		if err == nil {
			return nil
		}
		if !isRetryableAPIErr(err) || attempt == 30 {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
	return err
}

func isRetryableAPIErr(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "i/o timeout") ||
		strings.Contains(msg, "context deadline exceeded") ||
		strings.Contains(msg, "connection refused") ||
		strings.Contains(msg, "TLS handshake timeout")
}
