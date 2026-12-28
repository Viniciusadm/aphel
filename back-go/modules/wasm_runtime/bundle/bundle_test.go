package bundle

import (
	"archive/zip"
	"bytes"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"os"
	"strings"
	"testing"
)

const plain = "key = \"probe\"\nname = \"Probe\"\nversion = \"1.0.0\"\napi = 1\n"

func packed(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var written bytes.Buffer
	archive := zip.NewWriter(&written)
	for name, content := range files {
		entry, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		entry.Write([]byte(content))
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return written.Bytes()
}

func TestPackagesAreReadAndRefused(t *testing.T) {
	read, err := Read(packed(t, map[string]string{ManifestFile: plain, "./web/index.js": "export{}"}))
	if err != nil || read.Manifest.Key != "probe" || read.File("web/index.js") == nil || len(read.Checksum) != 64 {
		t.Fatalf("%+v, %v", read, err)
	}
	refusals := map[string]map[string]string{
		"unsafe path":               {ManifestFile: plain, "../escape": ""},
		"has no plugin.toml":        {"backend.wasm": ""},
		"is not UTF-8":              {ManifestFile: "\xff"},
		"the web entry web/main.js": {ManifestFile: plain + "[web]\nentry = \"web/main.js\"\n"},
	}
	for expected, files := range refusals {
		if _, err := Read(packed(t, files)); err == nil || !strings.Contains(err.Error(), expected) {
			t.Errorf("expected %q, found %v", expected, err)
		}
	}
	if _, err := Read([]byte("nothing")); err == nil {
		t.Error("a file that is not a zip was read")
	}
}

func TestSignaturesVerify(t *testing.T) {
	pem, err := os.ReadFile("testdata/client-identity.pem")
	if err != nil {
		t.Fatal(err)
	}
	signed, err := Sign(string(pem), "rsa_pkcs1_sha256", []byte("document"))
	if err != nil {
		t.Fatal(err)
	}
	certificate, err := x509.ParseCertificate(signed.Certificates[0])
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("document"))
	if err := rsa.VerifyPKCS1v15(certificate.PublicKey.(*rsa.PublicKey), crypto.SHA256, sum[:], signed.Value); err != nil {
		t.Error(err)
	}
	for _, algorithm := range []string{"ed25519", "unknown"} {
		if _, err := Sign(string(pem), algorithm, nil); err == nil {
			t.Errorf("%s was accepted", algorithm)
		}
	}
	if CheckIdentity(string(pem), []string{"rsa_pkcs1_sha1"}) != nil || CheckIdentity(string(pem), []string{"ed25519"}) == nil {
		t.Error("the identity check is wrong")
	}
}
