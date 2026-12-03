package gitx

import (
	"archive/tar"
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// newRepo creates a throwaway repository with one commit.
func newRepo(t *testing.T) *Repo {
	t.Helper()
	dir := t.TempDir()
	sh := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com",
			"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com",
			"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	sh("init", "-q", "-b", "main")
	sh("config", "user.name", "t")
	sh("config", "user.email", "t@example.com")
	write(t, dir, "a.txt", "one\n")
	write(t, dir, ".gitignore", "ignored.txt\n")
	sh("add", "-A")
	sh("commit", "-q", "-m", "init")
	r, err := Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func write(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestWorktreeTree(t *testing.T) {
	ctx := context.Background()
	r := newRepo(t)
	head, err := r.RevTree(ctx, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	clean, err := r.WorktreeTree(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if clean != head {
		t.Fatalf("clean worktree tree %s != HEAD tree %s", clean, head)
	}

	write(t, r.Root, "ignored.txt", "noise\n")
	if got, _ := r.WorktreeTree(ctx); got != head {
		t.Fatal("ignored files must not change the tree")
	}

	write(t, r.Root, "b.txt", "new\n")
	dirty, err := r.WorktreeTree(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if dirty == head {
		t.Fatal("untracked file should change the tree")
	}
	// The real index must be untouched.
	out, _ := r.Run(ctx, "status", "--porcelain")
	if out != "?? b.txt" {
		t.Fatalf("real index modified; status = %q", out)
	}
}

func TestExportAndNotes(t *testing.T) {
	ctx := context.Background()
	r := newRepo(t)
	tree, _ := r.RevTree(ctx, "HEAD")

	dest := filepath.Join(t.TempDir(), "src")
	if err := r.Export(ctx, tree, dest); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(dest, "a.txt")); err != nil || string(b) != "one\n" {
		t.Fatalf("export content: %q %v", b, err)
	}

	if _, found, err := r.ShowNote(ctx, NotesRef, tree); err != nil || found {
		t.Fatalf("expected no note: found=%v err=%v", found, err)
	}
	if err := r.WriteNote(ctx, NotesRef, tree, []byte("hello\n")); err != nil {
		t.Fatal(err)
	}
	data, found, err := r.ShowNote(ctx, NotesRef, tree)
	if err != nil || !found || string(data) != "hello\n" {
		t.Fatalf("note = %q found=%v err=%v", data, found, err)
	}
}

func TestUntarRejectsTraversal(t *testing.T) {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	_ = tw.WriteHeader(&tar.Header{Name: "../evil", Mode: 0o644, Size: 1, Typeflag: tar.TypeReg})
	_, _ = tw.Write([]byte("x"))
	_ = tw.Close()
	if err := untar(&buf, t.TempDir()); err == nil {
		t.Fatal("expected traversal to be rejected")
	}
}
