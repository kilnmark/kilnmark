// Package executor runs checks. Each backend declares a trust level that is
// recorded in the proof, so verifiers can require sealed execution.
package executor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"time"

	"kilnmark.dev/kilnmark/internal/config"
)

// Trust is how much a result from an executor can be relied on.
type Trust int

const (
	TrustLow    Trust = iota + 1 // unsealed host execution
	TrustMedium                  // container: pinned image, no network
	TrustHigh                    // bit-for-bit reproducible (e.g. Nix), future
)

func (t Trust) String() string {
	switch t {
	case TrustLow:
		return "low"
	case TrustMedium:
		return "medium"
	case TrustHigh:
		return "high"
	}
	return fmt.Sprintf("trust(%d)", int(t))
}

// ParseTrust parses "low", "medium" or "high".
func ParseTrust(s string) (Trust, error) {
	for _, t := range []Trust{TrustLow, TrustMedium, TrustHigh} {
		if t.String() == s {
			return t, nil
		}
	}
	return 0, fmt.Errorf("unknown trust level %q (want low, medium or high)", s)
}

// Spec is one execution request.
type Spec struct {
	Dir    string            // exported tree, writable scratch copy
	Check  config.Check      //
	Env    map[string]string // allowlisted variables only
	Output io.Writer         // combined stdout+stderr
}

// Result of running a check. A non-zero ExitCode is a failed check, not an
// error; Run returns an error only when the check couldn't be run at all.
type Result struct {
	ExitCode   int
	StartedOn  time.Time
	FinishedOn time.Time
}

// Executor is a backend that runs checks.
type Executor interface {
	Kind() string
	Trust() Trust
	// Identity digests what the executor runs *with*: the image digest for
	// oci, the toolchain probe outputs for host.
	Identity(ctx context.Context, c config.Check) (string, error)
	Run(ctx context.Context, s Spec) (Result, error)
}

// New returns the executor for kind.
func New(kind string) (Executor, error) {
	switch kind {
	case config.ExecutorHost:
		return Host{}, nil
	case config.ExecutorOCI:
		return NewOCI()
	}
	return nil, fmt.Errorf("unknown executor %q", kind)
}

func finish(res Result, err error) (Result, error) {
	res.FinishedOn = time.Now().UTC()
	var ee *exec.ExitError
	switch {
	case err == nil:
		return res, nil
	case errors.As(err, &ee):
		res.ExitCode = ee.ExitCode() // -1 if killed by a signal
		return res, nil
	default:
		return res, err
	}
}
