package executor

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"sort"
	"strings"
	"time"

	"kilnmark.dev/kilnmark/internal/config"
)

// Host runs checks directly on this machine against an exported copy of the
// tree with a scrubbed environment. It is NOT sealed (the host toolchain,
// network and caches are reachable), so its proofs carry trust "low".
type Host struct{}

func (Host) Kind() string { return config.ExecutorHost }
func (Host) Trust() Trust { return TrustLow }

// hostPassthrough is the minimal environment needed to find and run tools.
var hostPassthrough = []string{"PATH", "HOME", "TMPDIR", "LANG"}

func (Host) Identity(ctx context.Context, c config.Check) (string, error) {
	h := sha256.New()
	fmt.Fprintf(h, "kilnmark/host/v1\nplatform=%s/%s\n", runtime.GOOS, runtime.GOARCH)
	for _, probe := range c.Toolchain {
		out, err := exec.CommandContext(ctx, probe[0], probe[1:]...).CombinedOutput()
		if err != nil {
			return "", fmt.Errorf("toolchain probe %q: %w", strings.Join(probe, " "), err)
		}
		fmt.Fprintf(h, "probe=%q\noutput=%q\n", probe, out)
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil)), nil
}

func (Host) Run(ctx context.Context, s Spec) (Result, error) {
	cmd := exec.CommandContext(ctx, s.Check.Run[0], s.Check.Run[1:]...)
	cmd.Dir = s.Dir
	cmd.Env = hostEnv(s.Env)
	cmd.Stdout = s.Output
	cmd.Stderr = s.Output
	res := Result{StartedOn: time.Now().UTC()}
	return finish(res, cmd.Run())
}

func hostEnv(allow map[string]string) []string {
	env := map[string]string{}
	for _, k := range hostPassthrough {
		if v, ok := os.LookupEnv(k); ok {
			env[k] = v
		}
	}
	for k, v := range allow {
		env[k] = v
	}
	out := make([]string, 0, len(env))
	for k, v := range env {
		out = append(out, k+"="+v)
	}
	sort.Strings(out)
	return out
}
