package proof

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"

	"kilnmark.dev/kilnmark/internal/attest"
	"kilnmark.dev/kilnmark/internal/config"
	"kilnmark.dev/kilnmark/internal/executor"
	"kilnmark.dev/kilnmark/internal/sign"
	"kilnmark.dev/kilnmark/internal/store"
)

// VerifyOptions configures Verify.
type VerifyOptions struct {
	Tree     string
	Config   *config.File
	Check    string
	Verifier sign.Verifier
	Store    store.Store
	MinTrust executor.Trust
}

// Accepted describes the proof that satisfied verification.
type Accepted struct {
	SignedBy string `json:"signedBy"`
	Executor string `json:"executor"`
	Trust    string `json:"trust"`
	Key      string `json:"key"`
	Finished string `json:"finishedOn"`
}

// VerifyResult is the outcome for one check.
type VerifyResult struct {
	Tree        string    `json:"tree"`
	Check       string    `json:"check"`
	CheckDigest string    `json:"checkDigest"`
	Verified    bool      `json:"verified"`
	Accepted    *Accepted `json:"accepted,omitempty"`
	// Rejected explains why each candidate proof on this tree was refused.
	Rejected []string `json:"rejected,omitempty"`
}

// Verify succeeds when tree carries at least one proof for check that is
// (1) about this exact tree, (2) for the current definition of the check,
// (3) a pass, (4) from an executor at or above MinTrust, and (5) signed by
// an allowed signer over the exact payload.
//
// Matching uses tree + check digest, not the full key: the executor
// identity (host toolchain) and env values legitimately differ between the
// prover and the verifier, and are policed via MinTrust instead.
func Verify(ctx context.Context, o VerifyOptions) (*VerifyResult, error) {
	chk, ok := o.Config.Checks[o.Check]
	if !ok {
		return nil, fmt.Errorf("unknown check %q (have: %v)", o.Check, o.Config.Names())
	}
	vr := &VerifyResult{Tree: o.Tree, Check: o.Check, CheckDigest: chk.Digest()}

	envs, err := o.Store.Get(ctx, o.Tree)
	if err != nil {
		return nil, err
	}
	for _, env := range envs {
		acc, why := checkEnvelope(ctx, o, vr.CheckDigest, env)
		if acc != nil {
			vr.Verified, vr.Accepted = true, acc
			return vr, nil
		}
		if why != "" {
			vr.Rejected = append(vr.Rejected, why)
		}
	}
	return vr, nil
}

// checkEnvelope returns the accepted proof, or a rejection reason. An empty
// reason means the envelope is simply for a different check (not noteworthy).
func checkEnvelope(ctx context.Context, o VerifyOptions, checkDigest string, env attest.Envelope) (*Accepted, string) {
	if env.PayloadType != attest.PayloadType {
		return nil, "unexpected payload type " + env.PayloadType
	}
	payload, err := env.DecodePayload()
	if err != nil {
		return nil, "malformed payload encoding"
	}
	var st attest.Statement
	if err := json.Unmarshal(payload, &st); err != nil {
		return nil, "malformed statement"
	}
	if st.Type != attest.StatementType || st.PredicateType != attest.PredicateType {
		return nil, "not a kilnmark result statement"
	}
	p := st.Predicate
	if p.Check.Name != o.Check {
		return nil, ""
	}
	if tree, ok := st.Tree(); !ok || tree != o.Tree {
		return nil, "statement is about a different tree"
	}
	if p.Check.Digest != checkDigest {
		return nil, "proof is for an older/different definition of the check"
	}
	if !p.Outcome.Passed {
		return nil, "recorded result is a failure"
	}
	trust, err := executor.ParseTrust(p.Executor.Trust)
	if err != nil || trust < o.MinTrust {
		return nil, fmt.Sprintf("executor trust %q is below required %q", p.Executor.Trust, o.MinTrust)
	}

	// Signature last: it's the expensive step, and the claims above are
	// only meaningful once it passes.
	pae := attest.PAE(env.PayloadType, payload)
	var sigErrs []string
	for _, s := range env.Signatures {
		sig, err := base64.StdEncoding.DecodeString(s.Sig)
		if err != nil {
			sigErrs = append(sigErrs, "malformed signature encoding")
			continue
		}
		principal, err := o.Verifier.Verify(ctx, pae, sig)
		if err != nil {
			sigErrs = append(sigErrs, err.Error())
			continue
		}
		return &Accepted{
			SignedBy: principal, Executor: p.Executor.Kind, Trust: p.Executor.Trust,
			Key: p.Key, Finished: p.FinishedOn.Format("2006-01-02T15:04:05Z07:00"),
		}, ""
	}
	if len(sigErrs) == 0 {
		return nil, "unsigned"
	}
	return nil, "signature rejected: " + sigErrs[0]
}

// findProof returns a valid, passing proof for check on tree whose full key
// equals keyDigest, or nil. Used by Prove to skip work that is already done.
func findProof(ctx context.Context, st store.Store, v sign.Verifier, tree, check, keyDigest string) (*Accepted, error) {
	envs, err := st.Get(ctx, tree)
	if err != nil {
		return nil, err
	}
	for _, env := range envs {
		payload, err := env.DecodePayload()
		if err != nil || env.PayloadType != attest.PayloadType {
			continue
		}
		var stmt attest.Statement
		if json.Unmarshal(payload, &stmt) != nil || stmt.PredicateType != attest.PredicateType {
			continue
		}
		p := stmt.Predicate
		if t, ok := stmt.Tree(); !ok || t != tree || p.Check.Name != check || p.Key != keyDigest || !p.Outcome.Passed {
			continue
		}
		pae := attest.PAE(env.PayloadType, payload)
		for _, s := range env.Signatures {
			sig, err := base64.StdEncoding.DecodeString(s.Sig)
			if err != nil {
				continue
			}
			if principal, err := v.Verify(ctx, pae, sig); err == nil {
				return &Accepted{SignedBy: principal, Executor: p.Executor.Kind, Trust: p.Executor.Trust, Key: p.Key}, nil
			}
		}
	}
	return nil, nil
}
