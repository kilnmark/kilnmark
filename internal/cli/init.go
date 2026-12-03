package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"kilnmark.dev/kilnmark/internal/config"
)

const goTemplate = `version: 1
checks:
  test:
    executor: host
    run: [go, test, ./...]
    toolchain:
      - [go, version]
  vet:
    executor: host
    run: [go, vet, ./...]
    toolchain:
      - [go, version]
`

const nodeTemplate = `version: 1
checks:
  test:
    executor: host
    # Dependencies must be installed inside the run: the tree is exported
    # fresh, so node_modules from your working copy is not available.
    run: [sh, -c, "npm ci && npm test"]
    toolchain:
      - [node, --version]
      - [npm, --version]
`

const genericTemplate = `version: 1
checks:
  test:
    executor: host
    run: [make, test]
    # For sealed runs, use a container pinned by digest:
    #   executor: oci
    #   image: docker.io/library/alpine@sha256:<digest>
`

func (a *app) initCmd() *cobra.Command {
	var keyFlag string
	return &cobra.Command{
		Use:   "init",
		Short: "Set up kilnmark in this repository",
		Long: "Writes " + config.FileName + " (if missing), adds your SSH signing key to " + AllowedSignersPath + ",\n" +
			"and configures the notes merge strategy used by `kilnmark sync`.",
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			r, err := a.repo(ctx)
			if err != nil {
				return err
			}

			cfgPath := filepath.Join(r.Root, config.FileName)
			if _, err := os.Stat(cfgPath); errors.Is(err, os.ErrNotExist) {
				tmpl := genericTemplate
				if exists(filepath.Join(r.Root, "go.mod")) {
					tmpl = goTemplate
				} else if exists(filepath.Join(r.Root, "package.json")) {
					tmpl = nodeTemplate
				}
				if err := os.WriteFile(cfgPath, []byte(tmpl), 0o644); err != nil {
					return err
				}
				fmt.Fprintf(a.stderr, "wrote %s\n", config.FileName)
			} else {
				fmt.Fprintf(a.stderr, "%s already exists; leaving it alone\n", config.FileName)
			}

			signer, err := a.signer(ctx, r, keyFlag)
			if err != nil {
				return err
			}
			defer signer.Close()
			pub, err := signer.PublicKey()
			if err != nil {
				return err
			}
			asPath := filepath.Join(r.Root, AllowedSignersPath)
			existing, _ := os.ReadFile(asPath)
			if strings.Contains(string(existing), pub) {
				fmt.Fprintf(a.stderr, "%s already trusts your key\n", AllowedSignersPath)
			} else {
				if err := os.MkdirAll(filepath.Dir(asPath), 0o755); err != nil {
					return err
				}
				line := fmt.Sprintf("%s namespaces=\"kilnmark\" %s\n", signer.Principal, pub)
				f, err := os.OpenFile(asPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
				if err != nil {
					return err
				}
				_, werr := f.WriteString(line)
				if cerr := f.Close(); werr == nil {
					werr = cerr
				}
				if werr != nil {
					return werr
				}
				fmt.Fprintf(a.stderr, "added %s to %s\n", signer.Principal, AllowedSignersPath)
			}

			if _, err := r.Run(ctx, "config", "notes.kilnmark.mergeStrategy", "cat_sort_uniq"); err != nil {
				return err
			}

			fmt.Fprintf(a.stderr, "\nNext:\n  git add %s %s && git commit -s -m \"Add kilnmark\"\n  kilnmark prove\n  kilnmark hook install\n  kilnmark sync        # share proofs with origin\n",
				config.FileName, AllowedSignersPath)
			return nil
		},
	}
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
