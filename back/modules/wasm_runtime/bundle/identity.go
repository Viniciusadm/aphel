package bundle

import (
	"bytes"
	"crypto"
	"crypto/ed25519"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/tls"
	"slices"

	"aphel/fault"
)

const ed25519Algorithm = "ed25519"

type Signature struct {
	Value        []byte   `json:"value"`
	Certificates [][]byte `json:"certificates"`
}

func refused() error {
	return fault.New(fault.Validation, "", "invalid signing identity, key type or algorithm")
}

func suits(key crypto.PrivateKey, algorithm string) bool {
	switch key.(type) {
	case *rsa.PrivateKey:
		return slices.Contains([]string{"rsa_pkcs1_sha256", "rsa_pkcs1_sha512", "rsa_pkcs1_sha1"}, algorithm)
	case ed25519.PrivateKey:
		return algorithm == ed25519Algorithm
	}
	return false
}

func CheckIdentity(pem string, algorithms []string) error {
	identity, err := tls.X509KeyPair([]byte(pem), []byte(pem))
	if err != nil || slices.ContainsFunc(algorithms, func(algorithm string) bool { return !suits(identity.PrivateKey, algorithm) }) {
		return refused()
	}
	return nil
}

func Sign(pem, algorithm string, content []byte) (*Signature, error) {
	identity, err := tls.X509KeyPair([]byte(pem), []byte(pem))
	if err != nil || !suits(identity.PrivateKey, algorithm) {
		return nil, refused()
	}
	digest, hash := content, crypto.Hash(0)
	switch algorithm {
	case "rsa_pkcs1_sha256":
		sum := sha256.Sum256(content)
		digest, hash = sum[:], crypto.SHA256
	case "rsa_pkcs1_sha512":
		sum := sha512.Sum512(content)
		digest, hash = sum[:], crypto.SHA512
	case "rsa_pkcs1_sha1":
		sum := sha1.Sum(content)
		digest, hash = sum[:], crypto.SHA1
	}
	value, err := identity.PrivateKey.(crypto.Signer).Sign(nil, digest, hash)
	if err != nil {
		return nil, refused()
	}
	return &Signature{Value: bytes.Clone(value), Certificates: identity.Certificate}, nil
}
