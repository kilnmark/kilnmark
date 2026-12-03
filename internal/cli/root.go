// Package cli wires the kilnmark command-line interface.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"kilnmark.dev/kilnmark/internal/gitx"
	"kilnmark.dev/kilnmark/internal/sign"
	"kilnmark.dev/kilnmark/internal/version"
)

// Exit codes: 0 ok, 1 a check failed or a proof is missing/invalid,
// 2 usage or environment error.
const (
	exitFail  = 1
	exitError = 2
)

// AllowedSignersPath is the trust root, relative to the repository root.
const AllowedSignersPath = ".kilnmark/allowed_signers"

type exitErr struct {
	code int
	msg  string
}

func (e *exitErr) Error() string { return e.msg }

func fail(format string, args ...any) error {
	return &exitErr{code: exitFail, msg: fmt.Sprintf(format, args...)}
}

type app struct {
	jsonOut bool
	dir     string
	stdout  io.Writer
	stderr  io.Writer
}

// Execute runs the CLI and returns the process exit code.
func Execute() int {
	a := &app{stdout: os.Stdout, stderr: os.Stderr}
	err := a.root().Execute()
	if err == nil {
		return 0
	}
	var ee *exitErr
	if errors.As(err, &ee) {
		if ee.msg != "" {
			fmt.Fprintln(a.stderr, "kilnmark:", ee.msg)
		}
		return ee.code
	}
	fmt.Fprintln(a.stderr, "kilnmark:", err)
	return exitError
}

func (a *app) root() *cobra.Command {
	root := &cobra.Command{
		Use:           "kilnmark",
		Short:         "Signed, portable proof that a change was verified",
		Long:          "Kilnmark runs checks in a controlled environment, signs the result, and stores it\nwith the repository keyed on the git tree hash, so any machine can verify it later.",
		Version:       version.Version,
		SilenceErrors: true,
		SilenceUsage:  true,
	}
	root.PersistentFlags().BoolVar(&a.jsonOut, "json", false, "machine-readable JSON output on stdout")
	root.PersistentFlags().StringVarP(&a.dir, "dir", "C", ".", "run as if started in this directory")
	root.AddCommand(a.initCmd(), a.proveCmd(), a.verifyCmd(), a.syncCmd(), a.hookCmd(), a.versionCmd())
	return root
}

func (a *app) repo(ctx context.Context) (*gitx.Repo, error) {
	return gitx.Open(ctx, a.dir)
}

// tree resolves --rev, or the working tree when rev is empty.
func (a *app) tree(ctx context.Context, r *gitx.Repo, rev string) (string, string, error) {
	if rev == "" {
		t, err := r.WorktreeTree(ctx)
		return t, "working tree", err
	}
	t, err := r.RevTree(ctx, rev)
	return t, rev, err
}

func (a *app) signer(ctx context.Context, r *gitx.Repo, keyFlag string) (*sign.SSHSigner, error) {
	key := keyFlag
	if key == "" {
		var err error
		if key, err = r.Config(ctx, "user.signingkey"); err != nil {
			return nil, err
		}
	}
	principal, err := r.Config(ctx, "user.email")
	if err != nil {
		return nil, err
	}
	if principal == "" {
		return nil, errors.New("git config user.email is not set (used as the signer principal)")
	}
	return sign.NewSSHSigner(key, principal)
}

// allowedSigners loads the trust root. It is read from trustRef, never from
// the tree being verified, so a change can't vouch for itself by adding
// its own key. Without an explicit trust ref, an uncommitted file in the
// working copy is accepted with a warning (bootstrap case).
func (a *app) allowedSigners(ctx context.Context, r *gitx.Repo, path, trustRef string, explicitRef bool) ([]byte, error) {
	if path != "" {
		return os.ReadFile(path)
	}
	if r.RefExists(ctx, trustRef) {
		if tree, err := r.RevTree(ctx, trustRef); err == nil && r.FileExists(ctx, tree, AllowedSignersPath) {
			return r.ReadFile(ctx, tree, AllowedSignersPath)
		}
	}
	if explicitRef {
		return nil, fmt.Errorf("%s not found at trust ref %s", AllowedSignersPath, trustRef)
	}
	b, err := os.ReadFile(filepath.Join(r.Root, AllowedSignersPath))
	if err != nil {
		return nil, fmt.Errorf("no trust root: %s is missing (run `kilnmark init`)", AllowedSignersPath)
	}
	fmt.Fprintf(a.stderr, "warning: using uncommitted %s from the working copy; commit it to make it the trust root\n", AllowedSignersPath)
	return b, nil
}

func (a *app) emitJSON(v any) error {
	enc := json.NewEncoder(a.stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func short(h string) string {
	if len(h) > 12 {
		return h[:12]
	}
	return h
}
