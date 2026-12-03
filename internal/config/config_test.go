package config

import (
	"strings"
	"testing"
)

func TestParseAndDigestStable(t *testing.T) {
	a, err := Parse([]byte(`
version: 1
checks:
  test:
    run: [go, test, ./...]
    env: [B, A, A]
`))
	if err != nil {
		t.Fatal(err)
	}
	b, err := Parse([]byte(`
version: 1
checks:
  test:
    executor: host
    run: [go, test, ./...]
    env: [A, B]
    toolchain: []
`))
	if err != nil {
		t.Fatal(err)
	}
	if da, db := a.Checks["test"].Digest(), b.Checks["test"].Digest(); da != db {
		t.Fatalf("equivalent checks hash differently: %s vs %s", da, db)
	}
}

func TestDigestChangesWithCommand(t *testing.T) {
	a := Check{Executor: ExecutorHost, Run: []string{"go", "test", "./..."}}
	b := Check{Executor: ExecutorHost, Run: []string{"go", "test", "./pkg/..."}}
	if a.Digest() == b.Digest() {
		t.Fatal("different commands must hash differently")
	}
}

func TestParseErrors(t *testing.T) {
	cases := map[string]string{
		"unpinned image": `
version: 1
checks:
  t: {executor: oci, image: "golang:1.27", run: [go, test]}`,
		"unknown field": `
version: 1
checks:
  t: {run: [true], sh: "nope"}`,
		"bad version": `
version: 2
checks:
  t: {run: [true]}`,
		"empty run": `
version: 1
checks:
  t: {run: []}`,
		"unknown prePush": `
version: 1
checks:
  t: {run: [true]}
prePush: [missing]`,
		"bad name": `
version: 1
checks:
  Test: {run: [true]}`,
	}
	for name, doc := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := Parse([]byte(doc)); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}

func TestCaptureEnv(t *testing.T) {
	env := map[string]string{"A": "1"}
	lookup := func(k string) (string, bool) { v, ok := env[k]; return v, ok }
	vals, d1 := CaptureEnv([]string{"A", "B"}, lookup)
	if vals["A"] != "1" || len(vals) != 1 {
		t.Fatalf("vals = %v", vals)
	}
	env["B"] = ""
	_, d2 := CaptureEnv([]string{"A", "B"}, lookup)
	if d1 == d2 {
		t.Fatal("unset and empty must differ")
	}
	if !strings.HasPrefix(d1, "sha256:") {
		t.Fatal(d1)
	}
}
