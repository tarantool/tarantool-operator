package instance

import (
	sdkmeta "tarantool-operator/pkg/sdk/meta"
	"tarantool-operator/pkg/sdk/platform"
)

// Platform role / label constants (shared across products).
const (
	LabelRole         = platform.LabelRole
	LabelShard        = platform.LabelShard
	LabelReplica      = platform.LabelReplica
	LabelVShardRole   = platform.LabelVShardRole
	VShardRolePrimary = "primary"
	VShardRoleReplica = "replica"
	RoleStorage       = sdkmeta.RoleStorage
)
