package k8scheck

import (
	"fmt"
	"strings"
)

// ActionError is a validation failure with an actionable next step (Failure clarity).
// Error() is "message; fix: …" for logs/Conditions; Message/Fix feed status.failure.
type ActionError struct {
	Msg string
	Fix string
}

func (e *ActionError) Error() string {
	if e == nil {
		return ""
	}
	return withFix(e.Msg, e.Fix)
}

func (e *ActionError) Message() string {
	if e == nil {
		return ""
	}
	return e.Msg
}

func (e *ActionError) Hint() string {
	if e == nil {
		return ""
	}
	return e.Fix
}

func fail(msg, fix string) error {
	return &ActionError{Msg: msg, Fix: fix}
}

func withFix(msg, fix string) string {
	if msg == "" {
		return "fix: " + fix
	}
	if fix == "" {
		return msg
	}
	return fmt.Sprintf("%s; fix: %s", msg, fix)
}

// SplitFix separates "…; fix: …" so controllers can fill status.failure without doubling.
func SplitFix(detail string) (string, string) {
	const sep = "; fix: "
	if i := strings.LastIndex(detail, sep); i >= 0 {
		return detail[:i], detail[i+len(sep):]
	}
	if strings.HasPrefix(detail, "fix: ") {
		return "", strings.TrimPrefix(detail, "fix: ")
	}
	return detail, ""
}
