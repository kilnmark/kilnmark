// Package sign provides signing and verification of proof envelopes.
package sign

import "context"

// Namespace is the SSH signature namespace for Kilnmark proofs, so a
// Kilnmark signature can never be replayed as a git commit signature (and
// vice versa).
const Namespace = "kilnmark"

// Signer signs data, returning the signature and a key/identity hint.
type Signer interface {
	Sign(ctx context.Context, data []byte) (sig []byte, keyID string, err error)
}

// Verifier checks a signature and returns the trusted principal that made it.
type Verifier interface {
	Verify(ctx context.Context, data, sig []byte) (principal string, err error)
}
