package executor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"kilnmark.dev/kilnmark/internal/config"
)

// OCI runs checks in a container via podman or docker: image pinned by
// digest, no network, only the exported tree mounted, only allowlisted env.
type OCI struct {
	Runtime string // path or name of podman/docker
}

// NewOCI picks a container runtime: $KILNMARK_OCI_RUNTIME, else podman,
// else docker.
func NewOCI() (*OCI, error) {
	if rt := os.Getenv("KILNMARK_OCI_RUNTIME"); rt != "" {
		return &OCI{Runtime: rt}, nil
	}
	for _, rt := range []string{"podman", "docker"} {
		if _, err := exec.LookPath(rt); err == nil {
			return &OCI{Runtime: rt}, nil
		}
	}
	return nil, errors.New("oci executor: neither podman nor docker found on PATH (set KILNMARK_OCI_RUNTIME)")
}

func (*OCI) Kind() string { return config.ExecutorOCI }
func (*OCI) Trust() Trust { return TrustMedium }

// Identity is the pinned image digest; config validation guarantees it.
func (*OCI) Identity(_ context.Context, c config.Check) (string, error) {
	i := strings.LastIndex(c.Image, "@")
	if i < 0 {
		return "", fmt.Errorf("image %q is not pinned by digest", c.Image)
	}
	return c.Image[i+1:], nil
}

func (o *OCI) Run(ctx context.Context, s Spec) (Result, error) {
	args := []string{
		"run", "--rm",
		"--network=none",
		"--mount", "type=bind,src=" + s.Dir + ",dst=/src",
		"--workdir", "/src",
		"--env", "HOME=/tmp",
	}
	// Rootful docker would create root-owned files in the scratch dir;
	// rootless podman already maps the container root to the invoking user.
	if filepath.Base(o.Runtime) == "docker" {
		args = append(args, "--user", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()))
	}
	keys := make([]string, 0, len(s.Env))
	for k := range s.Env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		args = append(args, "--env", k+"="+s.Env[k])
	}
	args = append(args, s.Check.Image)
	args = append(args, s.Check.Run...)

	cmd := exec.CommandContext(ctx, o.Runtime, args...)
	cmd.Stdout = s.Output
	cmd.Stderr = s.Output
	res := Result{StartedOn: time.Now().UTC()}
	return finish(res, cmd.Run())
}
