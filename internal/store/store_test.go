package store

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"os/exec"
	"testing"

	"kilnmark.dev/kilnmark/internal/attest"
	"kilnmark.dev/kilnmark/internal/gitx"
)

func newRepo(t *testing.T) (*gitx.Repo, string) {
	t.Helper()
	dir := t.TempDir()
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"},
		{"config", "user.name", "t"},
		{"config", "user.email", "t@example.com"},
		{"commit", "-q", "--allow-empty", "-m", "init"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	ctx := context.Background()
	r, err := gitx.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	tree, err := r.RevTree(ctx, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	return r, tree
}

// envelope builds an (unsigned-for-real) proof envelope; the store never
// verifies signatures, it only needs the check name and key ID.
func envelope(t *testing.T, tree, check, keyID, marker string) attest.Envelope {
	t.Helper()
	st := attest.NewStatement(tree, attest.Result{
		Check:     attest.CheckRef{Name: check},
		LogDigest: marker,
	})
	payload, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	return attest.Envelope{
		PayloadType: attest.PayloadType,
		Payload:     base64.StdEncoding.EncodeToString(payload),
		Signatures:  []attest.Signature{{KeyID: keyID, Sig: "c2ln"}},
	}
}

func marker(t *testing.T, e attest.Envelope) string {
	t.Helper()
	p, _ := e.DecodePayload()
	var st attest.Statement
	if err := json.Unmarshal(p, &st); err != nil {
		t.Fatal(err)
	}
	return st.Predicate.Check.Name + "/" + e.Signatures[0].KeyID + "/" + st.Predicate.LogDigest
}

func TestPutReplacesSameCheckAndSigner(t *testing.T) {
	ctx := context.Background()
	r, tree := newRepo(t)
	s := NewGitNotes(r)

	for _, e := range []attest.Envelope{
		envelope(t, tree, "test", "alice", "1"),
		envelope(t, tree, "vet", "alice", "1"),
		envelope(t, tree, "test", "bob", "1"),
		envelope(t, tree, "test", "alice", "2"), // re-proof: replaces alice/test/1
	} {
		if err := s.Put(ctx, tree, e); err != nil {
			t.Fatal(err)
		}
	}

	got, err := s.Get(ctx, tree)
	if err != nil {
		t.Fatal(err)
	}
	have := map[string]bool{}
	for _, e := range got {
		have[marker(t, e)] = true
	}
	want := []string{"test/alice/2", "vet/alice/1", "test/bob/1"}
	if len(got) != len(want) {
		t.Fatalf("got %d proofs %v, want %v", len(got), have, want)
	}
	for _, w := range want {
		if !have[w] {
			t.Errorf("missing %s; have %v", w, have)
		}
	}
}
