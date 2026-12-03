// Package proof implements the prove and verify flows on top of the
// gitx, config, executor, attest, sign and store packages.
package proof

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"kilnmark.dev/kilnmark/internal/attest"
	"kilnmark.dev/kilnmark/internal/config"
	"kilnmark.dev/kilnmark/internal/executor"
	"kilnmark.dev/kilnmark/internal/gitx"
	"kilnmark.dev/kilnmark/internal/key"
	"kilnmark.dev/kilnmark/internal/sign"
	"kilnmark.dev/kilnmark/internal/store"
	"kilnmark.dev/kilnmark/internal/version"
)

// LoadConfig reads kilnmark.yaml from tree. Reading it from the tree (not
// the working directory) means the check definition is covered by the same
// hash as the code it checks.
func LoadConfig(ctx context.Context, r *gitx.Repo, tree string) (*config.File, error) {
	if !r.FileExists(ctx, tree, config.FileName) {
		return nil, fmt.Errorf("%s not found in tree %s (run `kilnmark init` and commit it, or prove the working tree)", config.FileName, short(tree))
	}
	data, err := r.ReadFile(ctx, tree, config.FileName)
	if err != nil {
		return nil, err
	}
	return config.Parse(data)
}

// ProveOptions configures Prove.
type ProveOptions struct {
	Repo   *gitx.Repo
	Tree   string
	Config *config.File
	Check  string
	Signer sign.Signer
	Store  store.Store
	// Output receives the check's combined output as it runs.
	Output io.Writer
	// Verifier, when set, lets Prove skip a check that already has a valid
	// proof for the exact same key. Nil means always run.
	Verifier sign.Verifier
	// Force runs the check even if a matching proof exists.
	Force bool
}

// ProveResult summarizes one prove run.
type ProveResult struct {
	Tree     string        `json:"tree"`
	Check    string        `json:"check"`
	Key      string        `json:"key"`
	Executor string        `json:"executor"`
	Trust    string        `json:"trust"`
	Passed   bool          `json:"passed"`
	ExitCode int           `json:"exitCode"`
	Duration time.Duration `json:"durationNs"`
	Recorded bool          `json:"recorded"`
	// Skipped means an existing proof already covers this exact key; the
	// fields describe that proof and nothing was run.
	Skipped   bool   `json:"skipped,omitempty"`
	SignedBy  string `json:"signedBy,omitempty"`
	LogDigest string `json:"logDigest"`
}

// Prove runs one check against tree and, if it passes, records a signed
// proof. Failures are reported but not recorded.
func Prove(ctx context.Context, o ProveOptions) (*ProveResult, error) {
	chk, ok := o.Config.Checks[o.Check]
	if !ok {
		return nil, fmt.Errorf("unknown check %q (have: %v)", o.Check, o.Config.Names())
	}
	ex, err := executor.New(chk.Executor)
	if err != nil {
		return nil, err
	}
	execID, err := ex.Identity(ctx, chk)
	if err != nil {
		return nil, err
	}
	envVals, envDigest := config.CaptureEnv(chk.Env, os.LookupEnv)
	k := key.Key{
		Tree: o.Tree, Check: o.Check, CheckDigest: chk.Digest(),
		Executor: ex.Kind(), ExecutorID: execID, EnvDigest: envDigest,
	}

	if o.Verifier != nil && !o.Force {
		existing, err := findProof(ctx, o.Store, o.Verifier, o.Tree, o.Check, k.Digest())
		if err != nil {
			return nil, err
		}
		if existing != nil {
			return &ProveResult{
				Tree: o.Tree, Check: o.Check, Key: k.Digest(),
				Executor: existing.Executor, Trust: existing.Trust,
				Passed: true, Recorded: true, Skipped: true,
				SignedBy: existing.SignedBy,
			}, nil
		}
	}

	scratch, err := os.MkdirTemp("", "kilnmark-run-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(scratch)
	src := filepath.Join(scratch, "src")
	if err := o.Repo.Export(ctx, o.Tree, src); err != nil {
		return nil, err
	}

	logFile, err := os.Create(filepath.Join(scratch, "log"))
	if err != nil {
		return nil, err
	}
	defer logFile.Close()
	h := sha256.New()
	out := io.MultiWriter(logFile, h)
	if o.Output != nil {
		out = io.MultiWriter(logFile, h, o.Output)
	}

	res, err := ex.Run(ctx, executor.Spec{Dir: src, Check: chk, Env: envVals, Output: out})
	if err != nil {
		return nil, fmt.Errorf("run %s: %w", o.Check, err)
	}

	pr := &ProveResult{
		Tree: o.Tree, Check: o.Check, Key: k.Digest(),
		Executor: ex.Kind(), Trust: ex.Trust().String(),
		Passed: res.ExitCode == 0, ExitCode: res.ExitCode,
		Duration:  res.FinishedOn.Sub(res.StartedOn),
		LogDigest: "sha256:" + hex.EncodeToString(h.Sum(nil)),
	}
	if !pr.Passed {
		return pr, nil
	}

	stmt := attest.NewStatement(o.Tree, attest.Result{
		Key:        pr.Key,
		Check:      attest.CheckRef{Name: o.Check, Digest: k.CheckDigest},
		Executor:   attest.ExecutorRef{Kind: ex.Kind(), Identity: execID, Trust: pr.Trust},
		Env:        attest.EnvRef{Names: chk.Env, Digest: envDigest},
		Outcome:    attest.Outcome{Passed: true, ExitCode: 0},
		StartedOn:  res.StartedOn,
		FinishedOn: res.FinishedOn,
		LogDigest:  pr.LogDigest,
		Producer:   attest.Producer{Name: "kilnmark", Version: version.Version},
	})
	payload, err := json.Marshal(stmt)
	if err != nil {
		return nil, err
	}
	sig, keyID, err := o.Signer.Sign(ctx, attest.PAE(attest.PayloadType, payload))
	if err != nil {
		return nil, err
	}
	if err := o.Store.Put(ctx, o.Tree, attest.NewEnvelope(attest.PayloadType, payload, sig, keyID)); err != nil {
		return nil, fmt.Errorf("record proof: %w", err)
	}
	pr.Recorded = true
	pr.SignedBy = keyID
	return pr, nil
}

func short(h string) string {
	if len(h) > 12 {
		return h[:12]
	}
	return h
}
