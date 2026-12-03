package cli

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"kilnmark.dev/kilnmark/internal/config"
	"kilnmark.dev/kilnmark/internal/executor"
	"kilnmark.dev/kilnmark/internal/gitx"
	"kilnmark.dev/kilnmark/internal/proof"
	"kilnmark.dev/kilnmark/internal/sign"
	"kilnmark.dev/kilnmark/internal/store"
)

type trustFlags struct {
	allowedSigners string
	trustRef       string
	minTrust       string
}

func (t *trustFlags) register(cmd *cobra.Command) {
	cmd.Flags().StringVar(&t.allowedSigners, "allowed-signers", "", "allowed_signers file (overrides --trust-ref)")
	cmd.Flags().StringVar(&t.trustRef, "trust-ref", "HEAD", "ref whose "+AllowedSignersPath+" is the trust root (CI: use the base branch, e.g. origin/main)")
	cmd.Flags().StringVar(&t.minTrust, "min-trust", "low", "minimum executor trust: low, medium or high")
}

// verifyTree verifies checks on one tree and reports per-check results.
func (a *app) verifyTree(ctx context.Context, cmd *cobra.Command, r *gitx.Repo, tree string, cfg *config.File, checks []string, tf trustFlags) ([]*proof.VerifyResult, error) {
	minTrust, err := executor.ParseTrust(tf.minTrust)
	if err != nil {
		return nil, err
	}
	signers, err := a.allowedSigners(ctx, r, tf.allowedSigners, tf.trustRef, cmd.Flags().Changed("trust-ref"))
	if err != nil {
		return nil, err
	}
	verifier, err := sign.NewSSHVerifier(signers)
	if err != nil {
		return nil, err
	}
	defer verifier.Close()

	var results []*proof.VerifyResult
	for _, name := range checks {
		res, err := proof.Verify(ctx, proof.VerifyOptions{
			Tree: tree, Config: cfg, Check: name,
			Verifier: verifier, Store: store.NewGitNotes(r), MinTrust: minTrust,
		})
		if err != nil {
			return nil, err
		}
		results = append(results, res)
	}
	return results, nil
}

func (a *app) printVerify(label string, results []*proof.VerifyResult) (failed int) {
	for _, res := range results {
		if res.Verified {
			fmt.Fprintf(a.stderr, "ok    %-12s %s (%s)  signed by %s, %s executor, trust %s\n",
				res.Check, label, short(res.Tree), res.Accepted.SignedBy, res.Accepted.Executor, res.Accepted.Trust)
			continue
		}
		failed++
		fmt.Fprintf(a.stderr, "FAIL  %-12s %s (%s)  no valid proof\n", res.Check, label, short(res.Tree))
		for _, why := range res.Rejected {
			fmt.Fprintf(a.stderr, "        rejected: %s\n", why)
		}
	}
	return failed
}

func (a *app) verifyCmd() *cobra.Command {
	var rev string
	var tf trustFlags
	cmd := &cobra.Command{
		Use:   "verify [check...]",
		Short: "Check that valid, trusted proofs exist for a tree",
		Long: "Exits 0 only if every requested check (default: all) has a passing proof for the\n" +
			"exact tree, for the current check definition, signed by an allowed signer.",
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
			checks := args
			if len(checks) == 0 {
				checks = cfg.Names()
			}
			results, err := a.verifyTree(ctx, cmd, r, tree, cfg, checks, tf)
			if err != nil {
				return err
			}
			failed := a.printVerify(label, results)
			if a.jsonOut {
				if err := a.emitJSON(map[string]any{"tree": tree, "verified": failed == 0, "results": results}); err != nil {
					return err
				}
			}
			if failed > 0 {
				return fail("%d of %d checks unproven (run `kilnmark prove`)", failed, len(checks))
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&rev, "rev", "", "verify this revision instead of the working tree")
	tf.register(cmd)
	return cmd
}
