package attest

import "testing"

// Test vector from the DSSE protocol spec.
func TestPAE(t *testing.T) {
	got := string(PAE("http://example.com/HelloWorld", []byte("hello world")))
	want := "DSSEv1 29 http://example.com/HelloWorld 11 hello world"
	if got != want {
		t.Fatalf("PAE = %q, want %q", got, want)
	}
}

func TestStatementTree(t *testing.T) {
	s := NewStatement("abc123", Result{})
	if tree, ok := s.Tree(); !ok || tree != "abc123" {
		t.Fatalf("Tree() = %q, %v", tree, ok)
	}
	s.Subject = append(s.Subject, s.Subject[0])
	if _, ok := s.Tree(); ok {
		t.Fatal("multiple subjects must not resolve to a tree")
	}
}
