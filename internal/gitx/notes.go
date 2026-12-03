package gitx

import (
	"bytes"
	"context"
	"errors"
	"strings"
)

// ShowNote returns the note attached to obj under ref. found is false when
// there is no note (including when the notes ref doesn't exist yet).
func (r *Repo) ShowNote(ctx context.Context, ref, obj string) (data []byte, found bool, err error) {
	out, err := r.git(ctx, runOpts{}, "notes", "--ref="+ref, "show", obj)
	if err != nil {
		var ge *Error
		if errors.As(err, &ge) && strings.Contains(ge.Stderr, "no note found") {
			return nil, false, nil
		}
		return nil, false, err
	}
	return out, true, nil
}

// WriteNote replaces the note attached to obj under ref. Notes can annotate
// any object, including trees, which is what lets proofs follow content
// rather than commits.
func (r *Repo) WriteNote(ctx context.Context, ref, obj string, data []byte) error {
	_, err := r.git(ctx, runOpts{stdin: bytes.NewReader(data)},
		"notes", "--ref="+ref, "add", "--force", "--file=-", obj)
	return err
}

// SyncNotes fetches ref from remote into a tracking ref, merges it into the
// local ref with the cat_sort_uniq strategy (proof notes are sorted JSON
// lines, so this is a lossless union), then pushes the result back.
func (r *Repo) SyncNotes(ctx context.Context, remote, ref string, push bool) error {
	tracking := "refs/notes/kilnmark-remotes/" + remote
	_, err := r.git(ctx, runOpts{}, "fetch", "--no-tags", remote, "+"+ref+":"+tracking)
	fetched := err == nil
	if err != nil {
		var ge *Error
		if !(errors.As(err, &ge) && strings.Contains(ge.Stderr, "couldn't find remote ref")) {
			return err
		}
	}
	if fetched {
		if r.RefExists(ctx, ref) {
			if _, err := r.git(ctx, runOpts{}, "notes", "--ref="+ref, "merge", "--strategy=cat_sort_uniq", "--quiet", tracking); err != nil {
				return err
			}
		} else if _, err := r.git(ctx, runOpts{}, "update-ref", ref, tracking); err != nil {
			return err
		}
	}
	if push && r.RefExists(ctx, ref) {
		if _, err := r.git(ctx, runOpts{}, "push", "--no-verify", remote, ref+":"+ref); err != nil {
			return err
		}
	}
	return nil
}
