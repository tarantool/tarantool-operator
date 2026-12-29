package adapt

import (
	"strings"

	sdktypes "tarantool-operator/pkg/sdk/types"
)

// ScheduledBackupInput is product CR scheduled backup intent mapped to OpsDesire.
type ScheduledBackupInput struct {
	Enabled     bool
	Schedule    string
	Destination string
	S3SecretRef string
	Retention   int32
}

// ScheduledBackupSpec maps scheduled backup fields into sdktypes.BackupSpec.
func ScheduledBackupSpec(in ScheduledBackupInput) sdktypes.BackupSpec {
	return sdktypes.BackupSpec{
		Enabled:     in.Enabled,
		Schedule:    strings.TrimSpace(in.Schedule),
		Destination: strings.TrimSpace(in.Destination),
		S3SecretRef: strings.TrimSpace(in.S3SecretRef),
		Retention:   in.Retention,
	}
}

// OneShotBackupSpec maps one-shot backup CR fields into sdktypes.BackupSpec.
func OneShotBackupSpec(destination, s3SecretRef string) sdktypes.BackupSpec {
	return sdktypes.BackupSpec{
		Enabled:     true,
		Destination: strings.TrimSpace(destination),
		S3SecretRef: strings.TrimSpace(s3SecretRef),
	}
}
