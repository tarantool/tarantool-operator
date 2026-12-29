package workload

// Shared pod env vars and container port names for Tarantool app containers.
const (
	envTTInstanceName  = "TT_INSTANCE_NAME"
	envTTMemtxDir      = "TT_MEMTX_DIR"
	envTTWalDir        = "TT_WAL_DIR"
	envTTServiceString = "TT_SERVICE_STRING"
	portNameIproto     = "iproto"
	portNameMetrics    = "metrics"
)
