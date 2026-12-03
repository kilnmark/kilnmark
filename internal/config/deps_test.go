package config

import (
	"slices"
	"strings"
	"testing"
)

const pinned = "docker.io/library/node@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func mustParse(t *testing.T, doc string) *File {
	t.Helper()
	f, err := Parse([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// The digest of a check without uses must not change, or every existing
// proof stops verifying. Golden value computed at af192b6 (pre-deps).
func TestCheckDigestUnchangedWithoutUses(t *testing.T) {
	c := Check{Executor: "host", Run: []string{"go", "test", "./..."}, Env: []string{"GOFLAGS"}, Toolchain: [][]string{{"go", "version"}}}
	const want = "sha256:c1104b682689aa3a8272a1e4b980dd20763776518fdb4054c35912a6cb4f3b82"
	if got := c.Digest(); got != want {
		t.Fatalf("digest changed: %s", got)
	}
	f := mustParse(t, `
version: 1
checks:
  test:
    executor: host
    run: [go, test, ./...]
    env: [GOFLAGS]
    toolchain:
      - [go, version]
`)
	if f.Deps != nil {
		t.Fatalf("Deps = %v, want nil", f.Deps)
	}
	if got := f.Checks["test"].Digest(); got != want {
		t.Fatalf("parsed digest changed: %s", got)
	}
}

func TestCheckDigestIncludesUses(t *testing.T) {
	doc := func(uses string) string {
		return `
version: 1
deps:
  a: {preset: npm}
  b: {preset: go}
checks:
  t: {run: [true]` + uses + `}
`
	}
	none := mustParse(t, doc("")).Checks["t"].Digest()
	a := mustParse(t, doc(", uses: [a]")).Checks["t"].Digest()
	ab := mustParse(t, doc(", uses: [a, b]")).Checks["t"].Digest()
	ba := mustParse(t, doc(", uses: [b, a, a]")).Checks["t"].Digest()
	if none == a || a == ab {
		t.Fatal("adding a dependency set must change the check digest")
	}
	if ab != ba {
		t.Fatal("uses order and duplicates must not affect the digest")
	}
}

func TestPresetExpands(t *testing.T) {
	f := mustParse(t, `
version: 1
deps:
  node:
    preset: npm
    executor: oci
    image: `+pinned+`
  explicit:
    executor: oci
    image: `+pinned+`
    inputs: [package-lock.json, {path: .npmrc, optional: true}, package.json]
    run: [npm, ci, --no-audit, --no-fund]
    outputs:
      - path: node_modules/
    secrets: [NPM_TOKEN]
  gomod: {preset: go}
checks:
  t: {run: [true]}
`)
	node := f.Deps["node"]
	if node.Preset != "" {
		t.Fatalf("preset not cleared after expansion: %q", node.Preset)
	}
	if !slices.Equal(node.Run, []string{"npm", "ci", "--no-audit", "--no-fund"}) ||
		len(node.Outputs) != 1 || node.Outputs[0].Path != "node_modules" ||
		!slices.Equal(node.Secrets, []string{"NPM_TOKEN"}) {
		t.Fatalf("npm preset not applied: %+v", node)
	}
	if node.Digest() != f.Deps["explicit"].Digest() {
		t.Fatalf("preset and explicit form differ:\n%+v\n%+v", node, f.Deps["explicit"])
	}

	g := f.Deps["gomod"]
	if g.Executor != ExecutorHost || len(g.Outputs) != 1 || g.Outputs[0] != (Output{Cache: "gomodcache", Env: "GOMODCACHE"}) {
		t.Fatalf("go preset not applied: %+v", g)
	}
	if g.CheckEnv["GOFLAGS"] != "-mod=readonly" || g.CheckEnv["GOPROXY"] != "off" {
		t.Fatalf("go preset checkEnv: %v", g.CheckEnv)
	}
	if !slices.Equal(g.Inputs, []Input{{Path: "go.mod"}, {Path: "go.sum", Optional: true}}) {
		t.Fatalf("go preset inputs: %v", g.Inputs)
	}
}

func TestPresetOverrides(t *testing.T) {
	f := mustParse(t, `
version: 1
deps:
  node:
    preset: npm
    run: [npm, ci]
    secrets: []
    env: [NODE_ENV]
checks:
  t: {run: [true]}
`)
	n := f.Deps["node"]
	if !slices.Equal(n.Run, []string{"npm", "ci"}) {
		t.Fatalf("run not overridden: %v", n.Run)
	}
	if n.Secrets != nil {
		t.Fatalf("explicit empty secrets should clear the preset's: %v", n.Secrets)
	}
	if !slices.Equal(n.Env, []string{"NODE_ENV"}) {
		t.Fatalf("env: %v", n.Env)
	}
	if len(n.Inputs) != 3 || n.Outputs[0].Path != "node_modules" {
		t.Fatalf("unset fields should come from the preset: %+v", n)
	}
	// Overrides must not leak back into the shared preset.
	if !slices.Equal(Presets["npm"].Run, []string{"npm", "ci", "--no-audit", "--no-fund"}) || len(Presets["npm"].Secrets) != 1 {
		t.Fatalf("preset mutated: %+v", Presets["npm"])
	}
}

func TestDepsDigest(t *testing.T) {
	base := func(extra string) DepSet {
		f := mustParse(t, `
version: 1
deps:
  d:
    inputs: [go.mod]
    run: [go, mod, download]
    outputs: [{cache: m, env: GOMODCACHE}]
`+extra+`
checks:
  t: {run: [true]}
`)
		return f.Deps["d"]
	}
	d0 := base("")
	if d0.Digest() != base("    secrets: [TOKEN]\n").Digest() {
		t.Fatal("secrets must not enter the definition digest")
	}
	for name, extra := range map[string]string{
		"env":      "    env: [GOPRIVATE]\n",
		"checkEnv": "    checkEnv: {GOPROXY: \"off\"}\n",
		"executor": "    executor: oci\n    image: " + pinned + "\n",
	} {
		if d0.Digest() == base(extra).Digest() {
			t.Errorf("%s must change the definition digest", name)
		}
	}
	if !strings.HasPrefix(d0.Digest(), "sha256:") {
		t.Fatal(d0.Digest())
	}
}

func TestCheckInputs(t *testing.T) {
	d := mustParse(t, `
version: 1
deps:
  node: {preset: npm}
checks:
  t: {run: [true]}
`).Deps["node"]
	tree := map[string]bool{"package.json": true, "package-lock.json": true}
	if err := d.CheckInputs(func(p string) bool { return tree[p] }); err != nil {
		t.Fatalf("optional .npmrc missing should be fine: %v", err)
	}
	delete(tree, "package-lock.json")
	err := d.CheckInputs(func(p string) bool { return tree[p] })
	if err == nil || !strings.Contains(err.Error(), "package-lock.json") {
		t.Fatalf("want error naming package-lock.json, got %v", err)
	}
}

func TestDepsParseErrors(t *testing.T) {
	const ok = "    inputs: [go.mod]\n    run: [go, mod, download]\n    outputs: [{cache: m, env: GOMODCACHE}]\n"
	cases := []struct {
		name, deps, checks, want string
	}{
		{"unknown uses", "  d: {preset: go}\n", "    uses: [nope]\n", `check "t": uses: unknown dependency set "nope"`},
		{"uses without deps", "", "    uses: [nope]\n", `no deps: section`},
		{"glob input", "  d:\n    preset: go\n    inputs: [\"packages/*/package.json\"]\n", "", `deps "d": inputs[0]: "packages/*/package.json" looks like a glob`},
		{"escaping input", "  d:\n    preset: go\n    inputs: [../go.mod]\n", "", `deps "d": inputs[0]`},
		{"absolute input", "  d:\n    preset: go\n    inputs: [/etc/passwd]\n", "", `deps "d": inputs[0]`},
		{"no inputs", "  d:\n    preset: go\n    inputs: []\n", "", `deps "d": inputs:`},
		{"empty run", "  d:\n    preset: go\n    run: []\n", "", `deps "d": run:`},
		{"no run", "  d:\n    inputs: [go.mod]\n    outputs: [{path: vendor}]\n", "", `deps "d": run:`},
		{"no outputs", "  d:\n    preset: go\n    outputs: []\n", "", `deps "d": outputs:`},
		{"path and cache", "  d:\n    preset: go\n    outputs: [{path: x, cache: y, env: Y}]\n", "", `deps "d": outputs[0]: use either`},
		{"cache without env", "  d:\n    preset: go\n    outputs: [{cache: y}]\n", "", `deps "d": outputs[0].env`},
		{"empty output", "  d:\n    preset: go\n    outputs: [{}]\n", "", `deps "d": outputs[0]: needs`},
		{"glob output", "  d:\n    preset: go\n    outputs: [{path: \"out/*\"}]\n", "", `deps "d": outputs[0].path`},
		{"output over input", "  d:\n    preset: go\n    outputs: [{path: go.mod}]\n", "", `overlaps input "go.mod"`},
		{"nested outputs", "  d:\n    preset: go\n    outputs: [{path: a}, {path: a/b}]\n", "", `overlaps output`},
		{"unknown output field", "  d:\n    preset: go\n    outputs: [{dir: x}]\n", "", `field dir not found`},
		{"unknown set field", "  d:\n    preset: go\n    sh: nope\n", "", `field sh not found`},
		{"unknown preset", "  d: {preset: pnpm}\n", "", `deps "d": preset: unknown preset "pnpm" (want one of go, npm)`},
		{"secret in env", "  d:\n    preset: npm\n    env: [NPM_TOKEN]\n", "", `deps "d": secrets: NPM_TOKEN is also listed in env`},
		{"unpinned image", "  d:\n    preset: go\n    executor: oci\n    image: golang:1.25\n", "", `deps "d": image:`},
		{"host with image", "  d:\n    preset: go\n    image: " + pinned + "\n", "", `deps "d": image:`},
		{"bad set name", "  D:\n" + ok, "", `invalid dependency set name "D"`},
		{"sets collide", "  a: {preset: npm}\n  b: {preset: npm}\n", "    uses: [a, b]\n", `sets "a" and "b" both write "node_modules"`},
		{"sets set same env", "  a: {preset: go}\n  b:\n    preset: go\n    outputs: [{cache: other, env: OTHER}]\n", "    uses: [a, b]\n", `both set GOFLAGS`},
		{"check env set by deps", "  d: {preset: go}\n", "    uses: [d]\n    env: [GOPROXY]\n", `env: GOPROXY is set by dependency set "d"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			doc := "version: 1\n"
			if tc.deps != "" {
				doc += "deps:\n" + tc.deps
			}
			doc += "checks:\n  t:\n    run: [\"true\"]\n" + tc.checks
			_, err := Parse([]byte(doc))
			if err == nil {
				t.Fatalf("expected error containing %q", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %q does not contain %q", err, tc.want)
			}
		})
	}
}
