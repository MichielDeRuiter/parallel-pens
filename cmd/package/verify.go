package main

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Match a canonical set of expected names. Never use paths supplied by a
// checksum list or an archive to choose where files are read or written.
func verify(dir string, key ed25519.PublicKey, native bool, extract string) error {
	sums, err := os.ReadFile(filepath.Join(dir, "SHA256SUMS"))
	if err != nil {
		return err
	}
	sig, err := os.ReadFile(filepath.Join(dir, "SHA256SUMS.sig"))
	if err != nil || !ed25519.Verify(key, sums, sig) {
		return errors.New("invalid checksum signature")
	}
	var expected bytes.Buffer
	var local []byte
	for _, pair := range targets(native) {
		filename := "parallel-pens-" + pair + ".zip"
		raw, err := os.ReadFile(filepath.Join(dir, filename))
		if err != nil {
			return err
		}
		fmt.Fprintf(&expected, "%x  %s\n", sha256.Sum256(raw), filename)
		if !bytes.HasPrefix(sums, expected.Bytes()) {
			return fmt.Errorf("checksum mismatch for %s", filename)
		}
		name := "parallel-pens"
		if strings.HasPrefix(pair, "windows-") {
			name += ".exe"
		}
		binary, err := verifyArchive(raw, name, key)
		if err != nil {
			return fmt.Errorf("%s: %w", filename, err)
		}
		if pair == runtime.GOOS+"-"+runtime.GOARCH {
			local = binary
		}
	}
	if !bytes.Equal(sums, expected.Bytes()) {
		return errors.New("unexpected release file list")
	}
	if extract == "" {
		return nil
	}
	if len(local) == 0 {
		return errors.New("no executable for this host")
	}
	f, err := os.OpenFile(extract, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0700)
	if err != nil {
		return err
	}
	_, writeErr := f.Write(local)
	return errors.Join(writeErr, f.Close())
}

func verifyArchive(raw []byte, name string, key ed25519.PublicKey) ([]byte, error) {
	r, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return nil, err
	}
	contents := map[string][]byte{}
	expected := map[string]bool{name: true, name + ".sig": true, "START-HERE.txt": true, "LICENSE": true, "README.md": true, "docs/go-guide.md": true, "docs/go-verification.md": true}
	for _, f := range r.File {
		if !expected[f.Name] || !f.Mode().IsRegular() || f.UncompressedSize64 > 128<<20 || f.UncompressedSize64 == 0 || f.Name == name && f.Mode()&0111 == 0 {
			return nil, errors.New("unexpected or invalid archive entry")
		}
		delete(expected, f.Name)
		stream, err := f.Open()
		if err != nil {
			return nil, err
		}
		data, err := io.ReadAll(io.LimitReader(stream, 128<<20+1))
		closeErr := stream.Close()
		if err != nil || closeErr != nil || uint64(len(data)) != f.UncompressedSize64 {
			return nil, errors.New("unreadable archive entry")
		}
		contents[f.Name] = data
	}
	if len(expected) > 0 || !ed25519.Verify(key, contents[name], contents[name+".sig"]) {
		return nil, errors.New("incomplete package or invalid executable signature")
	}
	return contents[name], nil
}
