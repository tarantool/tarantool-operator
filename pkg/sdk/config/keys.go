package config

// YAML document keys and collector names shared across config builders.
const (
	yamlKeyGroups       = "groups"
	yamlKeyInstances    = "instances"
	yamlKeyIproto       = "iproto"
	yamlKeyAdvertise    = "advertise"
	yamlKeyClient       = "client"
	yamlKeyLogin        = "login"
	yamlKeyContext      = "context"
	yamlKeyCredentials  = "credentials"
	yamlKeyConfig       = "config"
	yamlKeyMemtx        = "memtx"
	yamlKeySnapshot     = "snapshot"
	yamlKeyEnabled      = "enabled"
	yamlKeyPassword     = "password"
	yamlKeyRoles        = "roles"
	yamlKeyReplication  = "replication"
	yamlKeySharding     = "sharding"
	yamlKeyReplicasets  = "replicasets"
	yamlKeyTransport    = "transport"
	yamlKeyPrefix       = "prefix"
	yamlKeyProvider     = "provider"
	yamlKeyWalModeWrite = "write"

	collectorConfigContext = "config-context"
	collectorReplication   = "replication"

	roleSuper = "super"
)
