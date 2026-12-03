package cli

import (
	"fmt"
	"io"
	"time"

	"github.com/spf13/cobra"

	"kilnmark.dev/kilnmark/internal/proof"
	"kilnmark.dev/kilnmark/internal/store"
)

func (a *app) proveCmd() *cobra.Command {
	var rev, keyFlag string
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

			// Check output goes to stderr so --json stdout stays parseable.
			var output io.Writer = a.stderr
			var results []*proof.ProveResult
			failed := 0
			for _, name := range checks {
				fmt.Fprintf(a.stderr, "==> %s on %s (%s)\n", name, label, short(tree))
				res, err := proof.Prove(ctx, proof.ProveOptions{
					Repo: r, Tree: tree, Config: cfg, Check: name,
					Signer: signer, Store: store.NewGitNotes(r), Output: output,
				})
				if err != nil {
					return err
				}
				results = append(results, res)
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
	return cmd
}
