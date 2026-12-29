package naming

import "fmt"

// ReplicasetName returns RFC replicaset CR name: {group}-{NNN} (e.g. storages-001).
func ReplicasetName(group string, index int) string {
	return fmt.Sprintf("%s-%03d", group, index)
}

// InstanceName returns RFC instance name: {replicaset}-{ordinal}.
func InstanceName(replicaset string, ordinal int) string {
	return fmt.Sprintf("%s-%d", replicaset, ordinal)
}

// Group names the operator gives its two replicaset groups.
const (
	GroupRouters  = "routers"
	GroupStorages = "storages"
)

// RouterHost is the in-cluster DNS name of the first router pod. Replicaset
// pods are reachable as {pod}.{headless service}, and the operator names them
// routers-001-0.routers-001. A client outside the pods, such as the vshard
// bootstrap or a Job, connects here.
func RouterHost(namespace string) string {
	rs := ReplicasetName(GroupRouters, 1)
	return fmt.Sprintf("%s.%s.%s.svc.cluster.local", InstanceName(rs, 0), rs, namespace)
}

// StoragePod returns the pod name and headless Service of a storage member.
// shard is zero-based and replica is the ordinal inside the replicaset.
func StoragePod(shard, replica int) (string, string) {
	headless := ReplicasetName(GroupStorages, shard+1)
	return InstanceName(headless, replica), headless
}
