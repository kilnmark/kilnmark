package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"kilnmark.dev/kilnmark/internal/gitx"
	"kilnmark.dev/kilnmark/internal/version"
)

func (a *app) syncCmd() *cobra.Command {
	var noPush bool
	cmd := &cobra.Command{
		Use:   "sync [remote]",
		Short: "Fetch, merge and push proofs (refs/notes/kilnmark)",
		Long: "Proofs live in refs/notes/kilnmark, which git doesn't push or fetch by default.\n" +
			"sync fetches the remote's proofs, merges them losslessly (cat_sort_uniq), and pushes.\n" +
			"It never changes what a plain `git push` or `git fetch` does.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			remote := "origin"
			if len(args) == 1 {
				remote = args[0]
			}
			r, err := a.repo(ctx)
			if err != nil {
				return err
			}
			if err := r.SyncNotes(ctx, remote, gitx.NotesRef, !noPush); err != nil {
				return err
			}
			fmt.Fprintf(a.stderr, "synced %s with %s\n", gitx.NotesRef, remote)
			return nil
		},
	}
	cmd.Flags().BoolVar(&noPush, "no-push", false, "fetch and merge only")
	return cmd
}

func (a *app) versionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the version",
		Run: func(*cobra.Command, []string) {
			fmt.Fprintln(a.stdout, version.Version)
		},
	}
}
