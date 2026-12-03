// Package store persists proof envelopes keyed by git tree.
package store

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"strings"

	"kilnmark.dev/kilnmark/internal/attest"
	"kilnmark.dev/kilnmark/internal/gitx"
)

// Store is where proofs live. Implementations: git notes (default); OCI
// registry planned for M2.
type Store interface {
	Put(ctx context.Context, tree string, env attest.Envelope) error
	Get(ctx context.Context, tree string) ([]attest.Envelope, error)
}

// GitNotes stores proofs as a note on the tree object under
// refs/notes/kilnmark: one compact DSSE envelope per line, sorted and
// de-duplicated so the cat_sort_uniq merge strategy is a lossless union.
type GitNotes struct {
	Repo *gitx.Repo
	Ref  string
}

// NewGitNotes returns a store using the default notes ref.
func NewGitNotes(r *gitx.Repo) *GitNotes { return &GitNotes{Repo: r, Ref: gitx.NotesRef} }

func (g *GitNotes) lines(ctx context.Context, tree string) ([]string, error) {
	data, found, err := g.Repo.ShowNote(ctx, g.Ref, tree)
	if err != nil || !found {
		return nil, err
	}
	var out []string
	for _, l := range strings.Split(string(data), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out, nil
}

// Put implements Store.
func (g *GitNotes) Put(ctx context.Context, tree string, env attest.Envelope) error {
	existing, err := g.lines(ctx, tree)
	if err != nil {
		return err
	}
	b, err := json.Marshal(env)
	if err != nil {
		return err
	}
	all := slices.Compact(slices.Sorted(slices.Values(append(existing, string(b)))))
	var buf bytes.Buffer
	for _, l := range all {
		buf.WriteString(l)
		buf.WriteByte('\n')
	}
	return g.Repo.WriteNote(ctx, g.Ref, tree, buf.Bytes())
}

// Get implements Store. Malformed lines are skipped; they can't verify.
func (g *GitNotes) Get(ctx context.Context, tree string) ([]attest.Envelope, error) {
	lines, err := g.lines(ctx, tree)
	if err != nil {
		return nil, err
	}
	envs := make([]attest.Envelope, 0, len(lines))
	for _, l := range lines {
		var e attest.Envelope
		if json.Unmarshal([]byte(l), &e) == nil {
			envs = append(envs, e)
		}
	}
	return envs, nil
}
