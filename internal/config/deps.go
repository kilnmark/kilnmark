package config

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// DepSet is one named dependency set under deps: (spec m1-dependency-phase
// §4). Its fetch runs once per key, with network, against a sparse export of
// Inputs; checks opt in with uses: and see the captured Outputs.
type DepSet struct {
	// Preset names a built-in default block (see Presets). Fields set here
	// override the preset's field wholesale; an explicit empty list (e.g.
	// secrets: []) clears it. The preset name is not part of the digest: a
	// preset and its expanded form hash the same.
	Preset string `yaml:"preset,omitempty"`
	// Executor is "host" or "oci", as for checks.
	Executor string `yaml:"executor,omitempty"`
	// Image is required for the oci executor and must be pinned by digest.
	Image string `yaml:"image,omitempty"`
	// Inputs are git paths (files or directories) the fetch may read. Never
	// globs (D8).
	Inputs []Input `yaml:"inputs,omitempty"`
	// Run is the fetch argv. No shell is involved.
	Run []string `yaml:"run,omitempty"`
	// Outputs are what the fetch produces and checks consume.
	Outputs []Output `yaml:"outputs,omitempty"`
	// Env is the allowlist of variables passed to the fetch; their values are
	// part of the deps key.
	Env []string `yaml:"env,omitempty"`
	// Secrets are passed to the fetch only and never enter a key or proof
	// (D25).
	Secrets []string `yaml:"secrets,omitempty"`
	// CheckEnv is set, with these fixed values, in every check that uses the
	// set (the go preset uses it for GOFLAGS=-mod=readonly and GOPROXY=off).
	CheckEnv map[string]string `yaml:"checkEnv,omitempty"`
}

// Input is a git path the fetch may read. In YAML it is either a plain path
// or {path: ..., optional: true}. An optional input may be absent from the
// tree; any other missing input is an error.
type Input struct {
	Path     string `yaml:"path" json:"path"`
	Optional bool   `yaml:"optional,omitempty" json:"optional,omitempty"`
}

// UnmarshalYAML accepts a scalar path or a {path, optional} mapping.
func (in *Input) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		*in = Input{Path: n.Value}
		return nil
	}
	if n.Kind != yaml.MappingNode {
		return fmt.Errorf("line %d: input must be a path or {path, optional}", n.Line)
	}
	if err := checkKeys(n, "path", "optional"); err != nil {
		return err
	}
	type plain Input
	return n.Decode((*plain)(in))
}

// Output is either a workspace path (Path) or a cache directory outside the
// workspace exposed through an environment variable (Cache + Env).
type Output struct {
	Path  string `yaml:"path,omitempty" json:"path,omitempty"`
	Cache string `yaml:"cache,omitempty" json:"cache,omitempty"`
	Env   string `yaml:"env,omitempty" json:"env,omitempty"`
}

// UnmarshalYAML rejects unknown keys (node.Decode does not inherit the
// decoder's KnownFields setting).
func (o *Output) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind != yaml.MappingNode {
		return fmt.Errorf("line %d: output must be {path: ...} or {cache: ..., env: ...}", n.Line)
	}
	if err := checkKeys(n, "path", "cache", "env"); err != nil {
		return err
	}
	type plain Output
	return n.Decode((*plain)(o))
}

func checkKeys(n *yaml.Node, allowed ...string) error {
	for i := 0; i+1 < len(n.Content); i += 2 {
		k := n.Content[i]
		if !slices.Contains(allowed, k.Value) {
			return fmt.Errorf("line %d: field %s not found (want %s)", k.Line, k.Value, strings.Join(allowed, ", "))
		}
	}
	return nil
}

// Presets are the built-in dependency-set defaults (D23). They are data, not
// code: each is a DepSet a user could have written by hand. Presets never pin
// an image; km init writes one into kilnmark.yaml.
var Presets = map[string]DepSet{
	"npm": {
		Inputs: []Input{
			{Path: "package.json"},
			{Path: "package-lock.json"},
			{Path: ".npmrc", Optional: true},
		},
		Run:     []string{"npm", "ci", "--no-audit", "--no-fund"},
		Outputs: []Output{{Path: "node_modules"}},
		Secrets: []string{"NPM_TOKEN"},
	},
	"go": {
		Inputs: []Input{
			{Path: "go.mod"},
			{Path: "go.sum", Optional: true}, // absent when there are no deps
		},
		Run:      []string{"go", "mod", "download"},
		Outputs:  []Output{{Cache: "gomodcache", Env: "GOMODCACHE"}},
		CheckEnv: map[string]string{"GOFLAGS": "-mod=readonly", "GOPROXY": "off"},
	},
}

// presetNames is for error messages.
func presetNames() string {
	return strings.Join(slices.Sorted(maps.Keys(Presets)), ", ")
}

// applyPreset fills every field the user left unset from the named preset.
// A nil slice or map means "unset"; yaml decodes an explicit [] as non-nil.
func (d DepSet) applyPreset() (DepSet, error) {
	if d.Preset == "" {
		return d, nil
	}
	p, ok := Presets[d.Preset]
	if !ok {
		return d, fmt.Errorf("preset: unknown preset %q (want one of %s)", d.Preset, presetNames())
	}
	if d.Executor == "" {
		d.Executor = p.Executor
	}
	if d.Image == "" {
		d.Image = p.Image
	}
	if d.Inputs == nil {
		d.Inputs = slices.Clone(p.Inputs)
	}
	if d.Run == nil {
		d.Run = slices.Clone(p.Run)
	}
	if d.Outputs == nil {
		d.Outputs = slices.Clone(p.Outputs)
	}
	if d.Env == nil {
		d.Env = slices.Clone(p.Env)
	}
	if d.Secrets == nil {
		d.Secrets = slices.Clone(p.Secrets)
	}
	if d.CheckEnv == nil {
		d.CheckEnv = maps.Clone(p.CheckEnv)
	}
	return d, nil
}

// globChars are rejected in inputs and output paths (D8: a glob that misses
// an input means a false pass).
const globChars = "*?[]{}!"

// cleanRelPath validates a repo-relative path and returns its canonical form
// (trailing slash dropped).
func cleanRelPath(p string) (string, error) {
	if p == "" {
		return "", errors.New("empty path")
	}
	if strings.ContainsAny(p, globChars) {
		return "", fmt.Errorf("%q looks like a glob; list git paths explicitly (globs can silently miss files)", p)
	}
	if strings.Contains(p, `\`) {
		return "", fmt.Errorf("%q: use forward slashes", p)
	}
	trimmed := strings.TrimSuffix(p, "/")
	c := path.Clean(trimmed)
	if path.IsAbs(p) || c == "." || c == ".." || strings.HasPrefix(c, "../") || c != trimmed {
		return "", fmt.Errorf("%q must be a clean path relative to the repository root", p)
	}
	return c, nil
}

// within reports whether p is a or lies under a.
func within(p, a string) bool {
	return p == a || strings.HasPrefix(p, a+"/")
}

func (d DepSet) normalize() (DepSet, error) {
	d, err := d.applyPreset()
	if err != nil {
		return d, err
	}
	if d.Executor == "" {
		d.Executor = ExecutorHost
	}
	switch d.Executor {
	case ExecutorHost:
		if d.Image != "" {
			return d, errors.New("image: only valid with executor: oci")
		}
	case ExecutorOCI:
		if d.Image == "" {
			return d, errors.New("image: required with executor: oci")
		}
		if !pinnedImageRE.MatchString(d.Image) {
			return d, fmt.Errorf("image: %q must be pinned by digest (name@sha256:...)", d.Image)
		}
	default:
		return d, fmt.Errorf("executor: unknown executor %q (want host or oci)", d.Executor)
	}

	if len(d.Run) == 0 || d.Run[0] == "" {
		return d, errors.New("run: must be a non-empty argv list")
	}

	if len(d.Inputs) == 0 {
		return d, errors.New("inputs: at least one input is required (the lockfile the fetch depends on)")
	}
	seen := map[string]int{}
	inputs := make([]Input, 0, len(d.Inputs))
	for i, in := range d.Inputs {
		p, err := cleanRelPath(in.Path)
		if err != nil {
			return d, fmt.Errorf("inputs[%d]: %w", i, err)
		}
		if j, dup := seen[p]; dup {
			// Required wins over optional.
			inputs[j].Optional = inputs[j].Optional && in.Optional
			continue
		}
		seen[p] = len(inputs)
		inputs = append(inputs, Input{Path: p, Optional: in.Optional})
	}
	slices.SortFunc(inputs, func(a, b Input) int { return strings.Compare(a.Path, b.Path) })
	d.Inputs = inputs

	if len(d.Outputs) == 0 {
		return d, errors.New("outputs: at least one output is required")
	}
	var paths, caches, envs []string
	for i, o := range d.Outputs {
		switch {
		case o.Path != "" && (o.Cache != "" || o.Env != ""):
			return d, fmt.Errorf("outputs[%d]: use either path or cache+env, not both", i)
		case o.Path != "":
			p, err := cleanRelPath(o.Path)
			if err != nil {
				return d, fmt.Errorf("outputs[%d].path: %w", i, err)
			}
			for _, q := range paths {
				if within(p, q) || within(q, p) {
					return d, fmt.Errorf("outputs[%d].path: %q overlaps output %q", i, p, q)
				}
			}
			for _, in := range d.Inputs {
				if within(p, in.Path) || within(in.Path, p) {
					return d, fmt.Errorf("outputs[%d].path: %q overlaps input %q", i, p, in.Path)
				}
			}
			paths = append(paths, p)
			d.Outputs[i] = Output{Path: p}
		case o.Cache != "" || o.Env != "":
			if !checkNameRE.MatchString(o.Cache) {
				return d, fmt.Errorf("outputs[%d].cache: invalid cache name %q (use lowercase letters, digits, '.', '_', '-')", i, o.Cache)
			}
			if !envNameRE.MatchString(o.Env) {
				return d, fmt.Errorf("outputs[%d].env: cache output %q needs a valid env variable name, got %q", i, o.Cache, o.Env)
			}
			if slices.Contains(caches, o.Cache) {
				return d, fmt.Errorf("outputs[%d].cache: duplicate cache name %q", i, o.Cache)
			}
			if slices.Contains(envs, o.Env) {
				return d, fmt.Errorf("outputs[%d].env: %s is already set by another output", i, o.Env)
			}
			caches = append(caches, o.Cache)
			envs = append(envs, o.Env)
		default:
			return d, fmt.Errorf("outputs[%d]: needs path, or cache and env", i)
		}
	}
	slices.SortFunc(d.Outputs, func(a, b Output) int {
		return strings.Compare(a.Path+"\x00"+a.Cache, b.Path+"\x00"+b.Cache)
	})

	for field, names := range map[string][]string{"env": d.Env, "secrets": d.Secrets} {
		for _, e := range names {
			if !envNameRE.MatchString(e) {
				return d, fmt.Errorf("%s: invalid variable name %q", field, e)
			}
		}
	}
	for _, s := range d.Secrets {
		if slices.Contains(d.Env, s) {
			// Its value would enter the key, and with it the proof.
			return d, fmt.Errorf("secrets: %s is also listed in env; a variable is either a secret or part of the key, not both", s)
		}
		if slices.Contains(envs, s) {
			return d, fmt.Errorf("secrets: %s is set by a cache output", s)
		}
	}
	for _, e := range d.Env {
		if slices.Contains(envs, e) {
			return d, fmt.Errorf("env: %s is set by a cache output", e)
		}
	}
	for k := range d.CheckEnv {
		if !envNameRE.MatchString(k) {
			return d, fmt.Errorf("checkEnv: invalid variable name %q", k)
		}
		if slices.Contains(envs, k) {
			return d, fmt.Errorf("checkEnv: %s is set by a cache output", k)
		}
	}

	d.Env = canonNames(d.Env)
	d.Secrets = canonNames(d.Secrets)
	if len(d.CheckEnv) == 0 {
		d.CheckEnv = nil
	}
	d.Preset = "" // expanded; the name carries no meaning past this point
	return d, nil
}

func canonNames(s []string) []string {
	s = slices.Compact(slices.Sorted(slices.Values(s)))
	if len(s) == 0 {
		return nil
	}
	return s
}

// Digest returns the content digest of the set's normalized definition. It
// covers what is fetched and how, but not secrets (D25), env values (captured
// separately, like checks) or the input contents (those enter the deps key).
func (d DepSet) Digest() string {
	canon := struct {
		V        string            `json:"v"`
		Executor string            `json:"executor"`
		Image    string            `json:"image"`
		Inputs   []Input           `json:"inputs"`
		Run      []string          `json:"run"`
		Outputs  []Output          `json:"outputs"`
		Env      []string          `json:"env"`
		CheckEnv map[string]string `json:"checkEnv"` // encoding/json sorts keys
	}{"kilnmark/deps/v1", d.Executor, d.Image, d.Inputs, d.Run, d.Outputs, d.Env, d.CheckEnv}
	b, err := json.Marshal(canon)
	if err != nil {
		panic(err) // only strings, bools, slices and maps: cannot fail
	}
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// CheckInputs returns an error naming the first required input for which
// exists returns false. exists looks paths up in the tree being proved; the
// fetch (card 3) supplies it.
func (d DepSet) CheckInputs(exists func(path string) bool) error {
	for _, in := range d.Inputs {
		if !in.Optional && !exists(in.Path) {
			return fmt.Errorf("inputs: %q is not in the tree (list only files the repository contains, or mark it optional: true)", in.Path)
		}
	}
	return nil
}

// validateUses checks a check's uses against the defined sets and that the
// sets it combines don't collide with each other or with the check's env.
func validateUses(c Check, deps map[string]DepSet) error {
	pathOwner := map[string]string{} // path output -> set name
	envOwner := map[string]string{}  // env var set in the check -> set name
	for _, name := range c.Uses {
		d, ok := deps[name]
		if !ok {
			if len(deps) == 0 {
				return fmt.Errorf("uses: unknown dependency set %q (no deps: section defined)", name)
			}
			return fmt.Errorf("uses: unknown dependency set %q (defined: %s)", name, strings.Join(slices.Sorted(maps.Keys(deps)), ", "))
		}
		var envs []string
		for _, o := range d.Outputs {
			if o.Path == "" {
				envs = append(envs, o.Env)
				continue
			}
			for p, set := range pathOwner {
				if within(o.Path, p) || within(p, o.Path) {
					return fmt.Errorf("uses: sets %q and %q both write %q", set, name, overlapName(o.Path, p))
				}
			}
			pathOwner[o.Path] = name
		}
		envs = append(envs, slices.Sorted(maps.Keys(d.CheckEnv))...)
		for _, e := range envs {
			if set, dup := envOwner[e]; dup {
				return fmt.Errorf("uses: sets %q and %q both set %s", set, name, e)
			}
			envOwner[e] = name
		}
	}
	for _, e := range c.Env {
		if set, ok := envOwner[e]; ok {
			return fmt.Errorf("env: %s is set by dependency set %q; remove it from env", e, set)
		}
	}
	return nil
}

// overlapName returns the shorter (enclosing) of two overlapping paths.
func overlapName(a, b string) string {
	if len(a) < len(b) {
		return a
	}
	return b
}
