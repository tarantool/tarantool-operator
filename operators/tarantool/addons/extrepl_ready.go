package addons

import tarantoolv1alpha1 "tarantool-operator/operators/tarantool/api/v1alpha1"

func extReplReadyFromSpec(er *tarantoolv1alpha1.ExternalReplicationSpec, extReady bool) bool {
	if er == nil || !er.Enabled {
		return false
	}
	if tarantoolv1alpha1.ExtReplStrategyResolved(er) == tarantoolv1alpha1.ExtReplStrategyDeclareOnly {
		return true
	}
	return extReady
}
