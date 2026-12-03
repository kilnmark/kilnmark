package sign

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"testing"
)

func genKey(t *testing.T, dir, name string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", name, "-f", path).CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen: %v\n%s", err, out)
	}
	return path
}

func TestSSHRoundTrip(t *testing.T) {
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip("ssh-keygen not available")
	}
	ctx := context.Background()
	dir := t.TempDir()
	alice := genKey(t, dir, "alice")
	mallory := genKey(t, dir, "mallory")

	signer, err := NewSSHSigner(alice, "alice@example.com")
	if err != nil {
		t.Fatal(err)
	}
	defer signer.Close()
	pub, err := signer.PublicKey()
	if err != nil {
		t.Fatal(err)
	}
	allowed := []byte(`alice@example.com namespaces="kilnmark" ` + pub + "\n")
	v, err := NewSSHVerifier(allowed)
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()

	data := []byte("payload")
	sig, keyID, err := signer.Sign(ctx, data)
	if err != nil {
		t.Fatal(err)
	}
	if keyID != "alice@example.com" {
		t.Fatalf("keyID = %q", keyID)
	}
	if p, err := v.Verify(ctx, data, sig); err != nil || p != "alice@example.com" {
		t.Fatalf("Verify = %q, %v", p, err)
	}
	if _, err := v.Verify(ctx, []byte("tampered"), sig); err == nil {
		t.Fatal("tampered data verified")
	}

	ms, _ := NewSSHSigner(mallory, "alice@example.com")
	defer ms.Close()
	msig, _, err := ms.Sign(ctx, data)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v.Verify(ctx, data, msig); !errors.Is(err, ErrUnknownSigner) {
		t.Fatalf("unknown signer: err = %v", err)
	}
}
