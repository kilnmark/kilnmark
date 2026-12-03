// Package attest defines the Kilnmark result as an in-toto Statement v1
// wrapped in a DSSE envelope.
package attest

import (
	"time"
)

const (
	StatementType = "https://in-toto.io/Statement/v1"
	PredicateType = "https://kilnmark.dev/result/v0.1"
	PayloadType   = "application/vnd.in-toto+json"

	// SubjectName is the in-toto subject name for a git tree.
	SubjectName = "git-tree"
	// DigestGitTree is the in-toto digest-set key for git tree hashes.
	DigestGitTree = "gitTree"
)

// Statement is an in-toto Statement v1 carrying a Kilnmark Result.
type Statement struct {
	Type          string    `json:"_type"`
	Subject       []Subject `json:"subject"`
	PredicateType string    `json:"predicateType"`
	Predicate     Result    `json:"predicate"`
}

// Subject is an in-toto ResourceDescriptor (the subset we use).
type Subject struct {
	Name   string            `json:"name"`
	Digest map[string]string `json:"digest"`
}

// Result is the Kilnmark predicate.
type Result struct {
	Key        string      `json:"key"`
	Check      CheckRef    `json:"check"`
	Executor   ExecutorRef `json:"executor"`
	Env        EnvRef      `json:"env"`
	Outcome    Outcome     `json:"outcome"`
	StartedOn  time.Time   `json:"startedOn"`
	FinishedOn time.Time   `json:"finishedOn"`
	LogDigest  string      `json:"logDigest"`
	Producer   Producer    `json:"producer"`
}

type CheckRef struct {
	Name   string `json:"name"`
	Digest string `json:"digest"`
}

type ExecutorRef struct {
	Kind     string `json:"kind"`
	Identity string `json:"identity"`
	Trust    string `json:"trust"`
}

// EnvRef records which variables were allowlisted and a digest of their
// values. Values are never recorded (they may be secrets).
type EnvRef struct {
	Names  []string `json:"names,omitempty"`
	Digest string   `json:"digest"`
}

type Outcome struct {
	Passed   bool `json:"passed"`
	ExitCode int  `json:"exitCode"`
}

type Producer struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// NewStatement builds a statement about a git tree.
func NewStatement(tree string, r Result) Statement {
	return Statement{
		Type:          StatementType,
		Subject:       []Subject{{Name: SubjectName, Digest: map[string]string{DigestGitTree: tree}}},
		PredicateType: PredicateType,
		Predicate:     r,
	}
}

// Tree returns the git tree the statement is about, if it has exactly one
// git-tree subject.
func (s Statement) Tree() (string, bool) {
	if len(s.Subject) != 1 {
		return "", false
	}
	t, ok := s.Subject[0].Digest[DigestGitTree]
	return t, ok && t != ""
}
