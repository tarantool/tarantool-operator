// Package v2alpha1 contains generic Tarantool 3 API types (TtCluster, TtReplicaset).
//
// +kubebuilder:object:generate=true
// +groupName=tarantool.example.org
package v2alpha1

import (
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/scheme"
)

const (
	Group   = "tarantool.example.org"
	Version = "v2alpha1"
)

var (
	GroupVersion = schema.GroupVersion{Group: Group, Version: Version}

	SchemeBuilder = &scheme.Builder{GroupVersion: GroupVersion}

	AddToScheme = SchemeBuilder.AddToScheme
)
