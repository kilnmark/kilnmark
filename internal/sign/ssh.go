package sign

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// SSHSigner signs with `ssh-keygen -Y sign`, exactly as git does for SSH
// commit signing, so keys held in ssh-agent or on hardware tokens work.
type SSHSigner struct {
	Principal string // recorded as the DSSE keyid (usually user.email)
	keyFile   string
	useAgent  bool
	tmpDir    string
	publicKey string // set when known up front (literal keys)
}

// NewSSHSigner accepts the same forms as git's user.signingkey: a path to a
// private or public key file, or a literal public key ("key::ssh-ed25519 ..."
// or "ssh-ed25519 ..."), in which case the private key must be in ssh-agent.
func NewSSHSigner(signingKey, principal string) (*SSHSigner, error) {
	if signingKey == "" {
		return nil, errors.New("no SSH signing key: set git config user.signingkey (or pass --key)")
	}
	s := &SSHSigner{Principal: principal}
	literal := strings.TrimPrefix(signingKey, "key::")
	if literal != signingKey || isPublicKeyLiteral(signingKey) {
		dir, err := os.MkdirTemp("", "kilnmark-key-")
		if err != nil {
			return nil, err
		}
		s.tmpDir = dir
		s.keyFile = filepath.Join(dir, "key.pub")
		s.publicKey = strings.TrimSpace(literal)
		if err := os.WriteFile(s.keyFile, []byte(s.publicKey+"\n"), 0o600); err != nil {
			s.Close()
			return nil, err
		}
		s.useAgent = true
		return s, nil
	}
	if strings.HasPrefix(signingKey, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		signingKey = filepath.Join(home, signingKey[2:])
	}
	s.keyFile = signingKey
	return s, nil
}

func isPublicKeyLiteral(s string) bool {
	for _, p := range []string{"ssh-", "ecdsa-", "sk-ssh-", "sk-ecdsa-"} {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

// Close removes any temporary key material.
func (s *SSHSigner) Close() {
	if s.tmpDir != "" {
		os.RemoveAll(s.tmpDir)
	}
}

// PublicKey returns the signer's public key line ("ssh-ed25519 AAAA...").
func (s *SSHSigner) PublicKey() (string, error) {
	if s.publicKey != "" {
		return s.publicKey, nil
	}
	path := s.keyFile
	if !strings.HasSuffix(path, ".pub") {
		path += ".pub"
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read public key: %w", err)
	}
	fields := strings.Fields(string(b))
	if len(fields) < 2 {
		return "", fmt.Errorf("malformed public key in %s", path)
	}
	return fields[0] + " " + fields[1], nil
}

// Sign implements Signer.
func (s *SSHSigner) Sign(ctx context.Context, data []byte) ([]byte, string, error) {
	args := []string{"-Y", "sign", "-n", Namespace, "-f", s.keyFile}
	if s.useAgent {
		args = append(args, "-U")
	}
	cmd := exec.CommandContext(ctx, "ssh-keygen", args...)
	cmd.Stdin = bytes.NewReader(data)
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Run(); err != nil {
		return nil, "", fmt.Errorf("ssh-keygen sign: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return out.Bytes(), s.Principal, nil
}

// SSHVerifier verifies against an allowed_signers file (git's format, see
// ssh-keygen(1) "ALLOWED SIGNERS").
type SSHVerifier struct {
	dir  string
	file string
}

// NewSSHVerifier materializes allowedSigners to a private temp file.
func NewSSHVerifier(allowedSigners []byte) (*SSHVerifier, error) {
	dir, err := os.MkdirTemp("", "kilnmark-verify-")
	if err != nil {
		return nil, err
	}
	v := &SSHVerifier{dir: dir, file: filepath.Join(dir, "allowed_signers")}
	if err := os.WriteFile(v.file, allowedSigners, 0o600); err != nil {
		v.Close()
		return nil, err
	}
	return v, nil
}

// Close removes temporary files.
func (v *SSHVerifier) Close() { os.RemoveAll(v.dir) }

// ErrUnknownSigner means the signature isn't from any allowed signer.
var ErrUnknownSigner = errors.New("signature is not from an allowed signer")

// Verify implements Verifier.
func (v *SSHVerifier) Verify(ctx context.Context, data, sig []byte) (string, error) {
	sigFile, err := os.CreateTemp(v.dir, "sig-")
	if err != nil {
		return "", err
	}
	defer os.Remove(sigFile.Name())
	if _, err := sigFile.Write(sig); err != nil {
		sigFile.Close()
		return "", err
	}
	if err := sigFile.Close(); err != nil {
		return "", err
	}

	find := exec.CommandContext(ctx, "ssh-keygen", "-Y", "find-principals", "-s", sigFile.Name(), "-f", v.file)
	out, err := find.Output()
	if err != nil {
		return "", ErrUnknownSigner
	}
	for _, principal := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if principal == "" {
			continue
		}
		cmd := exec.CommandContext(ctx, "ssh-keygen", "-Y", "verify",
			"-f", v.file, "-I", principal, "-n", Namespace, "-s", sigFile.Name())
		cmd.Stdin = bytes.NewReader(data)
		if err := cmd.Run(); err == nil {
			return principal, nil
		}
	}
	return "", errors.New("signature does not verify")
}
