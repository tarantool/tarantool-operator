// Package delivery defines the config delivery contracts (Build, Deliver and Apply stay separate).
package delivery

import "context"

// Document is the L7a → L7b handoff: rendered YAML and publish fingerprint.
type Document struct {
	YAML        []byte
	Fingerprint string
}

// Publisher writes a config document to the selected backend.
type Publisher interface {
	Publish(ctx context.Context, doc Document) error
}
