// Command package builds offline distributions. It never publishes a release.
// Supply an Ed25519 PKCS#8 PEM on stdin or choose a disposable local test key.
package main

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
)

func key(local bool) (ed25519.PrivateKey, error) {
	if local {
		_, priv, err := ed25519.GenerateKey(nil)
		return priv, err
	}
	data, err := io.ReadAll(io.LimitReader(os.Stdin, 4096))
	if err != nil {
		return nil, err
	}
	block, rest := pem.Decode(data)
	if block == nil || block.Type != "PRIVATE KEY" || len(bytes.TrimSpace(rest)) != 0 {
		return nil, errors.New("provide a PKCS#8 Ed25519 signing key on stdin or use -local for testing")
	}
	k, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	priv, ok := k.(ed25519.PrivateKey)
	if err != nil || !ok {
		return nil, errors.New("invalid Ed25519 signing key")
	}
	return priv, nil
}

func bundle(name string, binary, sig []byte) ([]byte, error) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	add := func(filename string, data []byte, mode os.FileMode) error {
		h := &zip.FileHeader{Name: filename, Method: zip.Deflate}
		h.SetMode(mode)
		w, err := z.CreateHeader(h)
		if err == nil {
			_, err = w.Write(data)
		}
		return err
	}
	if err := add(name, binary, 0755); err != nil {
		return nil, err
	}
	if err := add(name+".sig", sig, 0644); err != nil {
		return nil, err
	}
	for _, path := range []string{"LICENSE", "README.md", "docs/go-guide.md", "docs/go-verification.md"} {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		if err = add(path, data, 0644); err != nil {
			return nil, err
		}
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func build(out string, priv ed25519.PrivateKey, local bool) error {
	if err := os.Mkdir(out, 0755); err != nil {
		return err
	}
	pub := priv.Public().(ed25519.PublicKey)
	public := "public-key.hex"
	if local {
		public = "LOCAL-TEST-KEY.hex"
	}
	if err := os.WriteFile(filepath.Join(out, public), []byte(fmt.Sprintf("%x\n", []byte(pub))), 0644); err != nil {
		return err
	}
	var sums bytes.Buffer
	for _, platform := range []string{"darwin", "linux", "windows"} {
		for _, arch := range []string{"arm64", "amd64"} {
			target := "parallel-pens-" + platform + "-" + arch
			dir := filepath.Join(out, target)
			if err := os.Mkdir(dir, 0755); err != nil {
				return err
			}
			name := "parallel-pens"
			if platform == "windows" {
				name += ".exe"
			}
			path := filepath.Join(dir, name)
			cmd := exec.Command("go", "build", "-buildvcs=false", "-trimpath", "-ldflags=-s -w", "-o", path, ".")
			cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS="+platform, "GOARCH="+arch)
			cmd.Stderr = os.Stderr
			if err := cmd.Run(); err != nil {
				return err
			}
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			sig := ed25519.Sign(priv, b)
			if !ed25519.Verify(pub, b, sig) {
				return errors.New("signature verification failed")
			}
			if err = os.WriteFile(path+".sig", sig, 0644); err != nil {
				return err
			}
			archive, err := bundle(name, b, sig)
			if err != nil {
				return err
			}
			if err = os.WriteFile(filepath.Join(out, target+".zip"), archive, 0644); err != nil {
				return err
			}
			fmt.Fprintf(&sums, "%x  %s.zip\n", sha256.Sum256(archive), target)
			fmt.Println(target)
		}
	}
	if err := os.WriteFile(filepath.Join(out, "SHA256SUMS"), sums.Bytes(), 0644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(out, "SHA256SUMS.sig"), ed25519.Sign(priv, sums.Bytes()), 0644)
}

func main() {
	local := flag.Bool("local", false, "use a disposable key for local verification only")
	out := flag.String("out", "dist", "new output directory")
	flag.Parse()
	priv, err := key(*local)
	if err != nil {
		log.Fatal(err)
	}
	if err = build(*out, priv, *local); err != nil {
		log.Fatal(err)
	}
}
