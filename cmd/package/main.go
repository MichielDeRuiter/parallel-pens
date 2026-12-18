// Command package builds offline distributions. It never publishes a release.
// Supply an Ed25519 PKCS#8 PEM on stdin or choose a disposable local test key.
package main

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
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
	for _, path := range []string{"LICENSE", "README.md", "docs/go-guide.md", "docs/go-verification.md", "docs/START-HERE.txt"} {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		if path == "docs/START-HERE.txt" {
			path = "START-HERE.txt"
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

func targets(native bool) []string {
	if native {
		return []string{runtime.GOOS + "-" + runtime.GOARCH}
	}
	return []string{"darwin-arm64", "darwin-amd64", "linux-arm64", "linux-amd64", "windows-arm64", "windows-amd64"}
}

func build(out string, priv ed25519.PrivateKey, local, native bool) error {
	if err := os.Mkdir(out, 0755); err != nil {
		return err
	}
	pub := priv.Public().(ed25519.PublicKey)
	public := "public-key"
	if local {
		public = "LOCAL-TEST-KEY"
	}
	der, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(out, public+".pem"), pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}), 0644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(out, public+".hex"), []byte(fmt.Sprintf("%x\n", []byte(pub))), 0644); err != nil {
		return err
	}
	var sums bytes.Buffer
	for _, pair := range targets(native) {
		platform, arch, _ := strings.Cut(pair, "-")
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
	if err := os.WriteFile(filepath.Join(out, "SHA256SUMS"), sums.Bytes(), 0644); err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(out, "SHA256SUMS.sig"), ed25519.Sign(priv, sums.Bytes()), 0644); err != nil {
		return err
	}
	return verify(out, pub, native, "")
}

func main() {
	local := flag.Bool("local", false, "use a disposable key for local verification only")
	out := flag.String("out", "dist", "distribution directory")
	native := flag.Bool("native", false, "build or verify only this platform")
	check := flag.String("check", "", "verify an existing distribution with the trusted hex public key")
	extract := flag.String("extract", "", "write the verified native binary to a new file (with -check)")
	flag.Parse()
	if flag.NArg() != 0 || (*check != "" && *local) || (*check == "" && *extract != "") {
		log.Fatal("invalid package options")
	}
	if *check != "" {
		pub, err := hex.DecodeString(*check)
		if err != nil || len(pub) != ed25519.PublicKeySize {
			log.Fatal("invalid Ed25519 public key")
		}
		if err := verify(*out, pub, *native, *extract); err != nil {
			log.Fatal(err)
		}
		fmt.Println("Verified signed checksums, archives and executables")
		return
	}
	priv, err := key(*local)
	if err != nil {
		log.Fatal(err)
	}
	if err = build(*out, priv, *local, *native); err != nil {
		log.Fatal(err)
	}
}
