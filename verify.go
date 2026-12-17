package main

import (
	"crypto/ed25519"
	"encoding/hex"
	"errors"
	"os"
)

// Use an independently authenticated public key and a raw Ed25519 signature
// over the finished executable. Never execute an unverified download here.
func verifyFile(args []string) (Object, error) {
	if len(args) != 3 {
		return nil, errors.New("verify BINARY PUBLIC_KEY_HEX SIGNATURE_FILE")
	}
	key, err := hex.DecodeString(args[1])
	if err != nil || len(key) != ed25519.PublicKeySize {
		return nil, errors.New("invalid Ed25519 public key")
	}
	st, err := os.Lstat(args[0])
	if err != nil || !st.Mode().IsRegular() || st.Size() == 0 || st.Size() > 128<<20 {
		return nil, errors.New("expected a regular executable under 128 MiB")
	}
	sigInfo, err := os.Lstat(args[2])
	if err != nil || !sigInfo.Mode().IsRegular() || sigInfo.Size() != ed25519.SignatureSize {
		return nil, errors.New("expected a 64-byte signature")
	}
	sig, err := os.ReadFile(args[2])
	if err != nil {
		return nil, err
	}
	binary, err := os.ReadFile(args[0])
	if err != nil {
		return nil, err
	}
	if !ed25519.Verify(key, binary, sig) {
		return nil, errors.New("release signature mismatch")
	}
	return Object{"verified": true, "sha256": hash(binary)}, nil
}
