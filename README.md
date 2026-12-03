# Kilnmark

**The proof travels with the code.**

Kilnmark makes verification a signed, portable record bound to a change's content.
Checks run in a sealed environment wherever the inputs already live (your machine, your agent's sandbox, a runner).
The result is signed and keyed on the git tree hash, and it travels with the repository.
Any CI system, merge queue, deploy gate or agent can verify it and skip work that's already proven.
Random re-checks on clean runners keep everyone honest.

Status: **pre-alpha**, M1 proof of concept. See the design charter in the Kleron wiki (`design/charter`).

## Install

```sh
go install kilnmark.dev/kilnmark/cmd/kilnmark@latest
```

Or download a prebuilt binary for Linux, macOS or Windows from
[GitHub Releases](https://github.com/kilnmark/kilnmark/releases) and check it against
`checksums.txt`. Optionally symlink it as `km`.

## Quick start

```sh
km init                         # kilnmark.yaml + .kilnmark/allowed_signers (your git SSH signing key)
git add kilnmark.yaml .kilnmark && git commit -s -m "Add kilnmark"
km prove                        # run checks, record signed proofs for passing ones
km verify                       # exit 0 only if every check has a valid, trusted proof
km hook install                 # block pushes of unproven commits
km sync                         # share proofs (refs/notes/kilnmark) with origin
```

Signing uses your existing git SSH signing key (`git config user.signingkey`), so keys in
ssh-agent work. Every command accepts `--json` for agents and scripts.

## How it works

| Step | What happens |
|---|---|
| Key | The **git tree hash** (of the working tree, including uncommitted changes, or of `--rev`), plus the check definition's digest, the executor identity and the allowlisted environment. |
| Run | The tree is exported to a scratch directory (untracked files can't leak in) and the check runs on the **host** (trust `low`) or in an **OCI container** pinned by digest with no network (trust `medium`). |
| Sign | An in-toto Statement v1 in a DSSE envelope, signed with `ssh-keygen -Y sign` (namespace `kilnmark`). |
| Store | A git note on the **tree object** under `refs/notes/kilnmark`. Proofs follow content, so they survive rebases, squashes and cherry-picks that produce the same tree. |
| Verify | Checks the signature against `.kilnmark/allowed_signers` read from a **trusted ref** (`--trust-ref`, default `HEAD`), never from the tree under test. In CI, pass the base branch: `--trust-ref origin/main`. |

## Layout

```
cmd/kilnmark        entry point
internal/cli        commands (init, prove, verify, sync, hook)
internal/proof      prove and verify flows
internal/config     kilnmark.yaml schema and check digests
internal/gitx       git plumbing: tree hashing, export, notes
internal/executor   host and OCI backends
internal/attest     in-toto statement and DSSE envelope
internal/sign       SSH signing and verification
internal/store      proof storage (git notes)
scripts/e2e.sh      M1 exit test (charter §14.6)
```

## Contributing

Contributions use the [DCO](DCO) (`git commit -s`). See [CONTRIBUTING.md](CONTRIBUTING.md).

## License

[Apache-2.0](LICENSE). "Kilnmark" is a trademark of the project; see [TRADEMARKS.md](TRADEMARKS.md).
