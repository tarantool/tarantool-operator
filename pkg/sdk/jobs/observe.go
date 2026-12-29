package jobs

import (
	"errors"
	"fmt"
)

// ErrJobFailed is returned when a one-shot Job reaches .status.failed > 0.
var ErrJobFailed = errors.New("job failed")

// Failf returns a failed-job error for the given Job name (wraps ErrJobFailed).
func Failf(jobName string) error {
	return fmt.Errorf("%w: %s", ErrJobFailed, jobName)
}
