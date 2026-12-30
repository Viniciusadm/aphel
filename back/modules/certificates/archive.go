package certificates

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"slices"
	"strings"
	"time"

	"aphel/fault"
	"aphel/text"

	"software.sslmate.com/src/go-pkcs12"
)

const (
	codeWrongPassword = "certificate_wrong_password"
	codeInvalidFile   = "certificate_invalid_file"
	codeAlgorithm     = "certificate_invalid_algorithm"

	unidentified   = "x509"
	usualAlgorithm = "rsa_pkcs1_sha256"
	secretSize     = 24
)

var commonName = asn1.ObjectIdentifier{2, 5, 4, 3}

type holder struct {
	name       string
	document   *string
	kind       string
	identifier *string

	responsible         *string
	responsibleDocument *string
	responsibleBirth    *time.Time
}

type opened struct {
	key    string
	leaf   *x509.Certificate
	chain  []string
	holder holder
}

func invalidFile(message string) error { return fault.New(fault.Validation, codeInvalidFile, message) }

func decode(file []byte, password string) (key any, chain []*x509.Certificate, err error) {
	key, leaf, others, err := pkcs12.DecodeChain(plain(file), password)
	switch {
	case err == nil:
		return key, append([]*x509.Certificate{leaf}, others...), nil
	case errors.Is(err, pkcs12.ErrIncorrectPassword), errors.Is(err, pkcs12.ErrDecryption):
		return nil, nil, fault.New(fault.Validation, codeWrongPassword, "a senha não abre este certificado; confira a senha do arquivo")
	case strings.Contains(err.Error(), "private key missing"):
		return nil, nil, invalidFile("o certificado não tem a chave privada")
	case strings.Contains(err.Error(), "certificate missing"):
		return nil, nil, invalidFile("o arquivo não tem o certificado")
	}
	return nil, nil, invalidFile("o arquivo não é um certificado A1 (.pfx ou .p12)")
}

func open(file []byte, password string, known []profile) (*opened, error) {
	key, chain, err := decode(file, password)
	if err != nil {
		return nil, err
	}
	signer, ok := key.(crypto.Signer)
	if !ok {
		return nil, invalidFile("chave privada ilegível")
	}
	position := slices.IndexFunc(chain, func(certificate *x509.Certificate) bool { return belongs(signer, certificate) })
	if position < 0 {
		return nil, invalidFile("a chave privada não corresponde ao certificado")
	}
	leaf := chain[position]
	chain = append([]*x509.Certificate{leaf}, slices.Delete(chain, position, position+1)...)
	content, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, invalidFile("chave privada ilegível")
	}
	found := &opened{key: string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: content})), leaf: leaf, holder: read(leaf, known)}
	for _, certificate := range chain {
		found.chain = append(found.chain, base64.StdEncoding.EncodeToString(certificate.Raw))
	}
	return found, nil
}

func belongs(key crypto.Signer, certificate *x509.Certificate) bool {
	public, ok := certificate.PublicKey.(interface{ Equal(crypto.PublicKey) bool })
	return ok && public.Equal(key.Public())
}

func nameOf(name pkix.Name) string {
	for _, attribute := range name.Names {
		if written, ok := attribute.Value.(string); ok && attribute.Type.Equal(commonName) {
			return written
		}
	}
	return ""
}

func read(certificate *x509.Certificate, known []profile) holder {
	name := nameOf(certificate.Subject)
	for index := range known {
		matched := &known[index]
		document := matched.Holder.text(certificate.Raw)
		if document == nil {
			continue
		}
		if at := strings.LastIndex(name, ":"); matched.StripNumber && at >= 0 && text.Digits(name[at+1:]) == name[at+1:] {
			name = name[:at]
		}
		return holder{
			name: strings.TrimSpace(name), document: document, kind: matched.Kind, identifier: &matched.Identifier,
			responsible: matched.Name.text(certificate.Raw), responsibleDocument: matched.Responsible.text(certificate.Raw),
			responsibleBirth: matched.Birth.date(certificate.Raw),
		}
	}
	return holder{name: strings.TrimSpace(name), kind: unidentified}
}

func serialOf(certificate *x509.Certificate) string {
	written := strings.ToUpper(certificate.SerialNumber.Text(16))
	if len(written)%2 == 1 && written != "0" {
		return "0" + written
	}
	return written
}

func fingerprintOf(certificate *x509.Certificate) string {
	sum := sha256.Sum256(certificate.Raw)
	return hex.EncodeToString(sum[:])
}

func unreadable() error {
	return fault.New(fault.Internal, "", "stored certificate is unreadable")
}

func storedKey(written string) (any, error) {
	block, _ := pem.Decode([]byte(written))
	if block == nil {
		return nil, unreadable()
	}
	key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, unreadable()
	}
	return key, nil
}

func storedChain(written []string) ([]*x509.Certificate, error) {
	chain := make([]*x509.Certificate, len(written))
	for index, encoded := range written {
		content, err := base64.StdEncoding.DecodeString(encoded)
		if err == nil {
			chain[index], err = x509.ParseCertificate(content)
		}
		if err != nil {
			return nil, unreadable()
		}
	}
	if len(chain) == 0 {
		return nil, unreadable()
	}
	return chain, nil
}

func signature(written, algorithm string, data []byte) ([]byte, error) {
	refused := fault.New(fault.Validation, codeAlgorithm, "use rsa_pkcs1_sha256 or rsa_pkcs1_sha512")
	var digest []byte
	var hash crypto.Hash
	switch algorithm {
	case usualAlgorithm:
		sum := sha256.Sum256(data)
		digest, hash = sum[:], crypto.SHA256
	case "rsa_pkcs1_sha512":
		sum := sha512.Sum512(data)
		digest, hash = sum[:], crypto.SHA512
	default:
		return nil, refused
	}
	key, err := storedKey(written)
	if err != nil {
		return nil, err
	}
	private, ok := key.(*rsa.PrivateKey)
	if !ok {
		return nil, refused
	}
	return rsa.SignPKCS1v15(rand.Reader, private, hash, digest)
}

func rebuilt(written string, chained []string) (file []byte, password string, err error) {
	key, err := storedKey(written)
	if err != nil {
		return nil, "", err
	}
	chain, err := storedChain(chained)
	if err != nil {
		return nil, "", err
	}
	secret := make([]byte, secretSize)
	rand.Read(secret)
	password = hex.EncodeToString(secret)
	file, err = pkcs12.Modern.Encode(key, chain[0], chain[1:], password)
	return file, password, err
}

func pemOf(written []string) (string, error) {
	chain, err := storedChain(written)
	var joined strings.Builder
	for _, certificate := range chain {
		joined.Write(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certificate.Raw}))
	}
	return joined.String(), err
}
