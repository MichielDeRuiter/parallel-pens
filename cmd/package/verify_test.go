package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestSignedArchive(t *testing.T) {
	t.Chdir(filepath.Join("..", ".."))
	dir := t.TempDir()
	pub, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	binary := []byte("test program")
	name := "parallel-pens"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	filename := "parallel-pens-" + runtime.GOOS + "-" + runtime.GOARCH + ".zip"
	write := func(name string, data []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	pack := func(sig []byte) {
		t.Helper()
		raw, err := bundle(name, binary, sig)
		if err != nil {
			t.Fatal(err)
		}
		sums := fmt.Appendf(nil, "%x  %s\n", sha256.Sum256(raw), filename)
		write(filename, raw)
		write("SHA256SUMS", sums)
		write("SHA256SUMS.sig", ed25519.Sign(key, sums))
	}
	pack(ed25519.Sign(key, binary))
	dest := filepath.Join(dir, name)
	if err := verify(dir, pub, true, dest); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(dest)
	if err != nil || string(b) != string(binary) {
		t.Fatal("incorrect extraction")
	}
	if verify(dir, pub, true, dest) == nil {
		t.Fatal("overwrote existing file")
	}
	other, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	if verify(dir, other, true, "") == nil {
		t.Fatal("accepted wrong key")
	}
	write(filename, []byte("tampered archive"))
	if verify(dir, pub, true, "") == nil {
		t.Fatal("accepted archive with changed bytes")
	}
	pack(ed25519.Sign(key, []byte("other binary")))
	if verify(dir, pub, true, "") == nil {
		t.Fatal("accepted wrong executable signature")
	}
	write("SHA256SUMS", []byte("wrong"))
	if verify(dir, pub, true, "") == nil {
		t.Fatal("accepted changed checksum list")
	}
}
