// Package config parses kilnmark.yaml and derives the canonical, hashable
// form of each check definition.
package config

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"regexp"
	"slices"
	"sort"

	"go.yaml.in/yaml/v3"
)

// FileName is the config file, read from the root of the tree being proved.
const FileName = "kilnmark.yaml"

// Executor kinds.
const (
	ExecutorHost = "host"
	ExecutorOCI  = "oci"
)

// File is the parsed kilnmark.yaml.
type File struct {
	Version int `yaml:"version"`
	// Deps declares dependency sets that checks opt into with uses.
	Deps   map[string]DepSet `yaml:"deps,omitempty"`
	Checks map[string]Check  `yaml:"checks"`
	// PrePush lists the checks the pre-push hook requires. Empty means all.
	PrePush []string `yaml:"prePush"`
}

// Check is one named, provable check.
type Check struct {
	// Executor is "host" (unsealed, low trust) or "oci" (container).
	Executor string `yaml:"executor"`
	// Run is the argv to execute. No shell is involved; use [sh, -c, ...] if
	// you need one.
	Run []string `yaml:"run"`
	// Image is required for the oci executor and must be pinned by digest.
	Image string `yaml:"image,omitempty"`
	// Env is the allowlist of environment variables passed through.
	Env []string `yaml:"env,omitempty"`
	// Toolchain lists probe commands (e.g. [go, version]) whose output
	// identifies the host toolchain. Host executor only.
	Toolchain [][]string `yaml:"toolchain,omitempty"`
	// Uses names the dependency sets (under deps:) fetched and materialized
	// before the check runs.
	Uses []string `yaml:"uses,omitempty"`
}

var (
	checkNameRE   = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)
	envNameRE     = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	pinnedImageRE = regexp.MustCompile(`@sha256:[0-9a-f]{64}$`)
)

// Parse decodes and validates a kilnmark.yaml document.
func Parse(data []byte) (*File, error) {
	var f File
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&f); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("%s is empty", FileName)
		}
		return nil, fmt.Errorf("parse %s: %w", FileName, err)
	}
	if f.Version != 1 {
		return nil, fmt.Errorf("%s: unsupported version %d (want 1)", FileName, f.Version)
	}
	if len(f.Checks) == 0 {
		return nil, fmt.Errorf("%s: no checks defined", FileName)
	}
	for _, name := range slices.Sorted(maps.Keys(f.Deps)) {
		d := f.Deps[name]
		if !checkNameRE.MatchString(name) {
			return nil, fmt.Errorf("%s: invalid dependency set name %q (use lowercase letters, digits, '.', '_', '-')", FileName, name)
		}
		norm, err := d.normalize()
		if err != nil {
			return nil, fmt.Errorf("%s: deps %q: %w", FileName, name, err)
		}
		f.Deps[name] = norm
	}
	for _, name := range f.Names() {
		c := f.Checks[name]
		norm, err := c.normalize()
		if err != nil {
			return nil, fmt.Errorf("%s: check %q: %w", FileName, name, err)
		}
		if !checkNameRE.MatchString(name) {
			return nil, fmt.Errorf("%s: invalid check name %q (use lowercase letters, digits, '.', '_', '-')", FileName, name)
		}
		if err := validateUses(norm, f.Deps); err != nil {
			return nil, fmt.Errorf("%s: check %q: %w", FileName, name, err)
		}
		f.Checks[name] = norm
	}
	for _, name := range f.PrePush {
		if _, ok := f.Checks[name]; !ok {
			return nil, fmt.Errorf("%s: prePush references unknown check %q", FileName, name)
		}
	}
	return &f, nil
}

// Names returns the check names in sorted order.
func (f *File) Names() []string {
	names := make([]string, 0, len(f.Checks))
	for n := range f.Checks {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// PrePushChecks returns the checks required by the pre-push hook.
func (f *File) PrePushChecks() []string {
	if len(f.PrePush) > 0 {
		return f.PrePush
	}
	return f.Names()
}

func (c Check) normalize() (Check, error) {
	if c.Executor == "" {
		c.Executor = ExecutorHost
	}
	switch c.Executor {
	case ExecutorHost:
		if c.Image != "" {
			return c, errors.New("image is only valid with executor: oci")
		}
	case ExecutorOCI:
		if c.Image == "" {
			return c, errors.New("executor oci requires image")
		}
		if !pinnedImageRE.MatchString(c.Image) {
			return c, fmt.Errorf("image %q must be pinned by digest (name@sha256:...)", c.Image)
		}
		if len(c.Toolchain) > 0 {
			return c, errors.New("toolchain probes are only valid with executor: host (the image digest identifies the toolchain)")
		}
	default:
		return c, fmt.Errorf("unknown executor %q (want host or oci)", c.Executor)
	}
	if len(c.Run) == 0 || c.Run[0] == "" {
		return c, errors.New("run must be a non-empty argv list")
	}
	for _, e := range c.Env {
		if !envNameRE.MatchString(e) {
			return c, fmt.Errorf("invalid env name %q", e)
		}
	}
	for _, p := range c.Toolchain {
		if len(p) == 0 || p[0] == "" {
			return c, errors.New("toolchain probes must be non-empty argv lists")
		}
	}
	// Canonicalize so semantically equal configs hash equally.
	c.Env = slices.Compact(slices.Sorted(slices.Values(c.Env)))
	if len(c.Env) == 0 {
		c.Env = nil
	}
	if len(c.Toolchain) == 0 {
		c.Toolchain = nil
	}
	for _, u := range c.Uses {
		if u == "" {
			return c, errors.New("uses: empty dependency set name")
		}
	}
	c.Uses = canonNames(c.Uses) // order-free: materialization rejects overlaps
	return c, nil
}

// Digest returns the content digest of the check's normalized definition.
// It covers everything that defines *what* is run, but not environment
// values (see CaptureEnv) or the host toolchain identity. Uses is included
// only when non-empty, so checks without deps keep their pre-deps digests and
// existing proofs stay valid.
func (c Check) Digest() string {
	canon := struct {
		V         string     `json:"v"`
		Executor  string     `json:"executor"`
		Run       []string   `json:"run"`
		Image     string     `json:"image"`
		Env       []string   `json:"env"`
		Toolchain [][]string `json:"toolchain"`
		Uses      []string   `json:"uses,omitempty"`
	}{"kilnmark/check/v1", c.Executor, c.Run, c.Image, c.Env, c.Toolchain, c.Uses}
	b, err := json.Marshal(canon)
	if err != nil {
		panic(err) // only strings and slices: cannot fail
	}
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// CaptureEnv reads the allowlisted variables via lookup and returns the
// values to pass to the executor plus a digest over them. Values themselves
// are never written into a proof, only the digest.
func CaptureEnv(names []string, lookup func(string) (string, bool)) (map[string]string, string) {
	vals := make(map[string]string, len(names))
	h := sha256.New()
	fmt.Fprintln(h, "kilnmark/env/v1")
	for _, name := range names { // already sorted by normalize
		if v, ok := lookup(name); ok {
			vals[name] = v
			fmt.Fprintf(h, "%s=%q\n", name, v)
		} else {
			fmt.Fprintf(h, "%s unset\n", name)
		}
	}
	return vals, "sha256:" + hex.EncodeToString(h.Sum(nil))
}
