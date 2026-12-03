# Contributing to Kilnmark

Thanks for your interest. Kilnmark is pre-alpha; the design charter lives in the
Kleron wiki (`design/charter`) and is the source of truth for direction.

## Developer Certificate of Origin (DCO)

Kilnmark uses the [Developer Certificate of Origin](DCO) instead of a CLA.
Every commit must carry a `Signed-off-by` trailer certifying that you wrote the
change or otherwise have the right to submit it under the project's license
(Apache-2.0):

```
Signed-off-by: Your Name <you@example.com>
```

Add it automatically with `git commit -s`. If you forgot, amend with
`git commit --amend -s --no-edit`, or for a range: `git rebase --signoff main`.

Contributions are licensed under Apache-2.0 (inbound = outbound). You keep your
copyright; no rights are assigned to anyone.

## Development

```sh
make build     # builds bin/kilnmark and the bin/km alias
make test      # go test ./...
make vet       # go vet ./...
```

Kilnmark dogfoods itself: `bin/km prove` runs the checks in `kilnmark.yaml` and
records signed proofs under `refs/notes/kilnmark`.

## Guidelines

- Keep the core platform-agnostic. Anything specific to a forge, CI system or
  cloud goes behind an adapter interface.
- Prefer existing standards (in-toto, DSSE, Sigstore, OCI) over new formats.
- Trust logic changes need tests that cover the failure cases (tampering,
  unknown signer, key mismatch), not just the happy path.
