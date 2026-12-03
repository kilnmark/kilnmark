// Package key defines the proof key: everything that determines whether a
// recorded result applies to a given piece of code.
package key

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
)

// Key identifies a proof. A proof is reusable exactly when its key matches.
type Key struct {
	Tree        string // git root tree hash
	Check       string // check name
	CheckDigest string // digest of the normalized check definition
	Executor    string // executor kind
	ExecutorID  string // image digest (oci) or toolchain digest (host)
	EnvDigest   string // digest of allowlisted environment values
}

// Digest returns a stable content digest of the key.
func (k Key) Digest() string {
	h := sha256.New()
	fmt.Fprintf(h, "kilnmark/key/v1\ntree=%s\ncheck=%s\ncheckDigest=%s\nexecutor=%s\nexecutorID=%s\nenvDigest=%s\n",
		k.Tree, k.Check, k.CheckDigest, k.Executor, k.ExecutorID, k.EnvDigest)
	return "sha256:" + hex.EncodeToString(h.Sum(nil))
}
