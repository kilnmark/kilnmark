package cli

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"kilnmark.dev/kilnmark/internal/config"
	"kilnmark.dev/kilnmark/internal/proof"
)

const hookMarker = "# installed by kilnmark"

const prePushScript = `#!/bin/sh
` + hookMarker + `
# Blocks pushes of commits whose tree lacks valid Kilnmark proofs.
# Bypass once with: git push --no-verify
exec "${KILNMARK:-kilnmark}" hook pre-push "$@"
`

func (a *app) hookCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "hook", Short: "Manage and run git hooks"}
	cmd.AddCommand(a.hookInstallCmd(), a.hookPrePushCmd())
	return cmd
}

func (a *app) hookInstallCmd() *cobra.Command {
	var force bool
	cmd := &cobra.Command{
		Use:   "install",
		Short: "Install the pre-push hook",
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			r, err := a.repo(ctx)
			if err != nil {
				return err
			}
			dir, err := r.HooksDir(ctx)
			if err != nil {
				return err
			}
			path := filepath.Join(dir, "pre-push")
			if existing, err := os.ReadFile(path); err == nil && !strings.Contains(string(existing), hookMarker) && !force {
				return fmt.Errorf("%s exists and wasn't installed by kilnmark (use --force to replace it)", path)
			} else if err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(path, []byte(prePushScript), 0o755); err != nil {
				return err
			}
			fmt.Fprintf(a.stderr, "installed %s\n", path)
			return nil
		},
	}
	cmd.Flags().BoolVar(&force, "force", false, "replace an existing pre-push hook")
	return cmd
}

func (a *app) hookPrePushCmd() *cobra.Command {
	var tf trustFlags
	cmd := &cobra.Command{
		Use:    "pre-push <remote> <url>",
		Short:  "Pre-push hook entry point (reads refs from stdin)",
		Hidden: true,
		Args:   cobra.MaximumNArgs(2),
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			r, err := a.repo(ctx)
			if err != nil {
				return err
			}
			failed := 0
			sc := bufio.NewScanner(cmd.InOrStdin())
			for sc.Scan() {
				// <local ref> <local oid> <remote ref> <remote oid>
				f := strings.Fields(sc.Text())
				if len(f) != 4 {
					continue
				}
				localRef, localOID := f[0], f[1]
				if strings.Trim(localOID, "0") == "" { // deletion
					continue
				}
				if !strings.HasPrefix(localRef, "refs/heads/") && !strings.HasPrefix(localRef, "refs/tags/") {
					continue // e.g. pushing refs/notes/kilnmark itself
				}
				tree, err := r.RevTree(ctx, localOID)
				if err != nil {
					return err
				}
				if !r.FileExists(ctx, tree, config.FileName) {
					fmt.Fprintf(a.stderr, "kilnmark: %s has no %s; skipping\n", localRef, config.FileName)
					continue
				}
				cfg, err := proof.LoadConfig(ctx, r, tree)
				if err != nil {
					return err
				}
				results, err := a.verifyTree(ctx, cmd, r, tree, cfg, cfg.PrePushChecks(), tf)
				if err != nil {
					return err
				}
				failed += a.printVerify(localRef, results)
			}
			if err := sc.Err(); err != nil {
				return err
			}
			if failed > 0 {
				return fail("push blocked: %d unproven check(s). Run `kilnmark prove` (or `git push --no-verify` to bypass)", failed)
			}
			return nil
		},
	}
	tf.register(cmd)
	return cmd
}
