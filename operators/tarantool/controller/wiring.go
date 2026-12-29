package controller

import (
	tarantoolwiring "tarantool-operator/operators/tarantool/internal/wiring"
	ttcontroller "tarantool-operator/operators/tt/controller"
)

// TtClusterWiring returns platform wiring for TDB multi-CR.
//
// +kubebuilder:rbac:groups=tarantool.example.org,resources=tarantoolclusters,verbs=get;list;watch
// +kubebuilder:rbac:groups=tarantool.example.org,resources=tarantoolclusters/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=tarantool.example.org,resources=tarantoolstorages,verbs=get;list;watch
// +kubebuilder:rbac:groups=tarantool.example.org,resources=tarantoolrouters,verbs=get;list;watch
func TtClusterWiring() ttcontroller.ClusterWiring {
	return tarantoolwiring.TtCluster()
}

// TtReplicasetWiring returns platform wiring for TDB TtReplicaset workloads.
//
// +kubebuilder:rbac:groups=tarantool.example.org,resources=tarantoolclusters,verbs=get;list;watch
// +kubebuilder:rbac:groups=tarantool.example.org,resources=tarantoolstorages,verbs=get;list;watch
// +kubebuilder:rbac:groups=tarantool.example.org,resources=tarantoolrouters,verbs=get;list;watch
func TtReplicasetWiring() ttcontroller.ReplicasetWiring {
	return tarantoolwiring.TtReplicaset()
}
