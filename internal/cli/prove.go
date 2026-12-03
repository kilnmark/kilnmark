package cli

import (
	"fmt"
	"io"
	"time"

	"github.com/spf13/cobra"

	"kilnmark.dev/kilnmark/internal/proof"
	"kilnmark.dev/kilnmark/internal/sign"
	"kilnmark.dev/kilnmark/internal/store"
)

func (a *app) proveCmd() *cobra.Command {
	var rev, keyFlag string
	var force bool
	cmd := &cobra.Command{
		Use:   "prove [check...]",
		Short: "Run checks and record signed proofs for passing ones",
		Long: "Runs each check (default: all) against an export of the tree and, when it passes,\n" +
			"records a signed proof on the tree under refs/notes/kilnmark.\n" +
			"Without --rev the working tree is proved, including uncommitted changes.",
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			r, err := a.repo(ctx)
			if err != nil {
				return err
			}
			tree, label, err := a.tree(ctx, r, rev)
			if err != nil {
				return err
			}
			cfg, err := proof.LoadConfig(ctx, r, tree)
			if err != nil {
				return err
			}
			signer, err := a.signer(ctx, r, keyFlag)
			if err != nil {
				return err
			}
			defer signer.Close()
			checks := args
			if len(checks) == 0 {
				checks = cfg.Names()
			}

			// With a trust root available, skip checks that already have a
			// valid proof for this exact key. No trust root: always run.
			var verifier *sign.SSHVerifier
			if !force {
				if signers, err := a.allowedSigners(ctx, r, "", "HEAD", false); err == nil {
					if verifier, err = sign.NewSSHVerifier(signers); err != nil {
						return err
					}
					defer verifier.Close()
				}
			}

			// Check output goes to stderr so --json stdout stays parseable.
			var output io.Writer = a.stderr
			var results []*proof.ProveResult
			failed := 0
			for _, name := range checks {
				fmt.Fprintf(a.stderr, "==> %s on %s (%s)\n", name, label, short(tree))
				res, err := proof.Prove(ctx, proof.ProveOptions{
					Repo: r, Tree: tree, Config: cfg, Check: name,
					Signer: signer, Store: store.NewGitNotes(r), Output: output,
					Verifier: optionalVerifier(verifier), Force: force,
				})
				if err != nil {
					return err
				}
				results = append(results, res)
				if res.Skipped {
					fmt.Fprintf(a.stderr, "==> %s: already proven (signed by %s), skipped; use --force to re-run\n", name, res.SignedBy)
					continue
				}
				if res.Passed {
					fmt.Fprintf(a.stderr, "==> %s: PASS in %s, proof recorded (%s executor, trust %s, signed by %s)\n",
						name, res.Duration.Round(time.Millisecond), res.Executor, res.Trust, res.SignedBy)
				} else {
					failed++
					fmt.Fprintf(a.stderr, "==> %s: FAIL (exit %d), no proof recorded\n", name, res.ExitCode)
				}
			}
			if a.jsonOut {
				if err := a.emitJSON(map[string]any{"tree": tree, "results": results}); err != nil {
					return err
				}
			}
			if failed > 0 {
				return fail("%d of %d checks failed", failed, len(checks))
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&rev, "rev", "", "prove this revision instead of the working tree")
	cmd.Flags().StringVar(&keyFlag, "key", "", "SSH signing key (default: git config user.signingkey)")
	cmd.Flags().BoolVar(&force, "force", false, "re-run checks even if a matching proof already exists")
	return cmd
}

// optionalVerifier avoids handing Prove a typed-nil interface.
func optionalVerifier(v *sign.SSHVerifier) sign.Verifier {
	if v == nil {
		return nil
	}
	return v
}
