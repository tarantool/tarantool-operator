package config

import (
	"errors"
	"fmt"
	"strings"

	goconfvalidator "github.com/tarantool/go-config/v2/validator"
)

// InvalidConfigReason is the pipeline/status reason for schema validation failures.
const InvalidConfigReason = "InvalidConfig"

// InvalidConfigError wraps go-config schema validation failures before publish.
type InvalidConfigError struct {
	KeyPath string
	Cause   error
}

func (e *InvalidConfigError) Error() string {
	if e.KeyPath != "" {
		return fmt.Sprintf("invalid config at %s: %s", e.KeyPath, formatValidationCause(e.Cause))
	}
	return "invalid config: " + formatValidationCause(e.Cause)
}

func (e *InvalidConfigError) Unwrap() error { return e.Cause }

// IsInvalidConfig reports whether err is a pre-publish schema validation failure.
func IsInvalidConfig(err error) bool {
	var ice *InvalidConfigError
	return errors.As(err, &ice)
}

// WrapValidationError converts go-config validation errors into InvalidConfigError.
func WrapValidationError(err error) error {
	if err == nil {
		return nil
	}
	return &InvalidConfigError{
		KeyPath: firstValidationKeyPath(err),
		Cause:   err,
	}
}

func firstValidationKeyPath(err error) string {
	var ve *goconfvalidator.ValidationError
	if errors.As(err, &ve) && ve != nil && len(ve.Path) > 0 {
		return ve.Path.String()
	}
	joined, ok := err.(interface{ Unwrap() []error })
	if !ok {
		return ""
	}
	for _, sub := range joined.Unwrap() {
		if kp := firstValidationKeyPath(sub); kp != "" {
			return kp
		}
	}
	return ""
}

func formatValidationCause(err error) string {
	if err == nil {
		return ""
	}
	var parts []string
	collectValidationMessages(err, &parts)
	if len(parts) == 0 {
		return err.Error()
	}
	return strings.Join(parts, "; ")
}

func collectValidationMessages(err error, parts *[]string) {
	if err == nil {
		return
	}
	var ve *goconfvalidator.ValidationError
	if errors.As(err, &ve) && ve != nil {
		*parts = append(*parts, ve.Error())
		return
	}
	joined, ok := err.(interface{ Unwrap() []error })
	if !ok {
		*parts = append(*parts, err.Error())
		return
	}
	for _, sub := range joined.Unwrap() {
		collectValidationMessages(sub, parts)
	}
}
