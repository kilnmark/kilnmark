// Package gitx wraps the git plumbing Kilnmark needs. It shells out to git
// (as git's own SSH signing does to ssh-keygen) so behaviour matches the
// user's git exactly, including SHA-256 repositories and config.
package gitx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// NotesRef is where proofs are stored.
const NotesRef = "refs/notes/kilnmark"

// Error is a failed git invocation.
type Error struct {
	Args     []string
	ExitCode int
	Stderr   string
}

func (e *Error) Error() string {
	msg := strings.TrimSpace(e.Stderr)
	if msg == "" {
		msg = fmt.Sprintf("exit status %d", e.ExitCode)
	}
	return fmt.Sprintf("git %s: %s", strings.Join(e.Args, " "), msg)
}

// Repo is a git working copy.
type Repo struct {
	Root   string // top-level working directory
	GitDir string // absolute git dir
}

type runOpts struct {
	env   []string
	stdin io.Reader
}

// Open finds the repository containing dir.
func Open(ctx context.Context, dir string) (*Repo, error) {
	out, err := run(ctx, dir, runOpts{}, "rev-parse", "--show-toplevel", "--absolute-git-dir")
	if err != nil {
		return nil, fmt.Errorf("not a git repository (or git unavailable): %w", err)
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) != 2 {
		return nil, fmt.Errorf("unexpected rev-parse output %q", out)
	}
	return &Repo{Root: lines[0], GitDir: lines[1]}, nil
}

func run(ctx context.Context, dir string, o runOpts, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	if o.env != nil {
		cmd.Env = append(os.Environ(), o.env...)
	}
	cmd.Stdin = o.stdin
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return stdout.Bytes(), &Error{Args: args, ExitCode: ee.ExitCode(), Stderr: stderr.String()}
		}
		return nil, fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return stdout.Bytes(), nil
}

func (r *Repo) git(ctx context.Context, o runOpts, args ...string) ([]byte, error) {
	return run(ctx, r.Root, o, args...)
}

func (r *Repo) gitString(ctx context.Context, args ...string) (string, error) {
	out, err := r.git(ctx, runOpts{}, args...)
	return strings.TrimSpace(string(out)), err
}

// Run executes an arbitrary git command in the repository.
func (r *Repo) Run(ctx context.Context, args ...string) (string, error) {
	return r.gitString(ctx, args...)
}

// HasHEAD reports whether HEAD points at a commit (false in a new repo).
func (r *Repo) HasHEAD(ctx context.Context) bool {
	_, err := r.git(ctx, runOpts{}, "rev-parse", "--verify", "--quiet", "HEAD^{commit}")
	return err == nil
}

// RevTree resolves a revision to its root tree hash.
func (r *Repo) RevTree(ctx context.Context, rev string) (string, error) {
	return r.gitString(ctx, "rev-parse", "--verify", "--end-of-options", rev+"^{tree}")
}

// WorktreeTree returns the tree hash the current working tree would have if
// committed with `git add -A`: tracked changes plus untracked, non-ignored
// files. The real index is never modified; a temporary copy is used.
func (r *Repo) WorktreeTree(ctx context.Context) (string, error) {
	tmp, err := os.MkdirTemp("", "kilnmark-index-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	idx := filepath.Join(tmp, "index")

	// Seed from the real index (keeps git's stat cache, so this is fast).
	if data, err := os.ReadFile(filepath.Join(r.GitDir, "index")); err == nil {
		if err := os.WriteFile(idx, data, 0o600); err != nil {
			return "", err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	o := runOpts{env: []string{"GIT_INDEX_FILE=" + idx}}
	if _, err := r.git(ctx, o, "add", "-A", "--", "."); err != nil {
		return "", err
	}
	out, err := r.git(ctx, o, "write-tree")
	return strings.TrimSpace(string(out)), err
}

// ReadFile returns the contents of path within tree.
func (r *Repo) ReadFile(ctx context.Context, tree, path string) ([]byte, error) {
	return r.git(ctx, runOpts{}, "cat-file", "blob", tree+":"+path)
}

// FileExists reports whether path exists as a blob within tree.
func (r *Repo) FileExists(ctx context.Context, tree, path string) bool {
	out, err := r.git(ctx, runOpts{}, "cat-file", "-t", tree+":"+path)
	return err == nil && strings.TrimSpace(string(out)) == "blob"
}

// Config returns a git config value, or "" if unset.
func (r *Repo) Config(ctx context.Context, key string) (string, error) {
	out, err := r.gitString(ctx, "config", "--get", key)
	var ge *Error
	if errors.As(err, &ge) && ge.ExitCode == 1 {
		return "", nil
	}
	return out, err
}

// HooksDir returns the absolute hooks directory (honours core.hooksPath).
func (r *Repo) HooksDir(ctx context.Context) (string, error) {
	p, err := r.gitString(ctx, "rev-parse", "--git-path", "hooks")
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(r.Root, p)
	}
	return p, nil
}

// RefExists reports whether ref resolves.
func (r *Repo) RefExists(ctx context.Context, ref string) bool {
	_, err := r.git(ctx, runOpts{}, "rev-parse", "--verify", "--quiet", ref)
	return err == nil
}
