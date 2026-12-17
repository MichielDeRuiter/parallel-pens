package main

import (
	"crypto/ed25519"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func TestReleaseSignature(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "candidate")
	pub, priv, err := ed25519.GenerateKey(nil)
	must(t, err)
	b := []byte("synthetic release")
	must(t, os.WriteFile(p, b, 0600))
	must(t, os.WriteFile(p+".sig", ed25519.Sign(priv, b), 0600))
	args := []string{p, hex.EncodeToString(pub), p + ".sig"}
	_, err = verifyFile(args)
	must(t, err)
	other, _, err := ed25519.GenerateKey(nil)
	must(t, err)
	if _, err = verifyFile([]string{p, hex.EncodeToString(other), p + ".sig"}); err == nil {
		t.Fatal("wrong key")
	}
	must(t, os.WriteFile(p, []byte("tampered"), 0600))
	if _, err = verifyFile(args); err == nil {
		t.Fatal("accepted tampering")
	}
}
