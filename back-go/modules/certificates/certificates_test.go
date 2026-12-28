package certificates

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/base64"
	"math/big"
	"testing"
	"time"

	"aphel/fault"

	"software.sslmate.com/src/go-pkcs12"
)

const (
	companyOID = "2.16.76.1.3.3"
	ownerOID   = "2.16.76.1.3.4"
)

func number(value int) *int { return &value }

func company() profile {
	format := "%d%m%Y"
	return profile{
		Kind: "e-CNPJ", Identifier: "cnpj", Document: "CNPJ", StripNumber: true,
		Holder:      extract{OID: companyOID, Digits: number(14)},
		Responsible: &extract{OID: ownerOID, Start: 8, Length: number(11), Digits: number(11)},
		Birth:       &extract{OID: ownerOID, Length: number(8), Format: &format},
	}
}

func issued(t *testing.T, format *pkcs12.Encoder) (file []byte, key *rsa.PrivateKey) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	other := func(oid asn1.ObjectIdentifier, text string) []byte {
		id, _ := asn1.Marshal(oid)
		value, _ := asn1.Marshal([]byte(text))
		wrapped, _ := asn1.Marshal(asn1.RawValue{Class: asn1.ClassContextSpecific, IsCompound: true, Bytes: value})
		name, _ := asn1.Marshal(asn1.RawValue{Class: asn1.ClassContextSpecific, IsCompound: true, Bytes: append(id, wrapped...)})
		return name
	}
	names, _ := asn1.Marshal(asn1.RawValue{Tag: asn1.TagSequence, IsCompound: true, Bytes: append(
		other(asn1.ObjectIdentifier{2, 16, 76, 1, 3, 3}, "12345678000195"),
		other(asn1.ObjectIdentifier{2, 16, 76, 1, 3, 4}, "0102198011122233344000")...)})
	template := &x509.Certificate{
		SerialNumber: big.NewInt(0xABC), Subject: pkix.Name{CommonName: "Empresa Exemplo:12345678000195"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(20 * day),
		ExtraExtensions: []pkix.Extension{{Id: asn1.ObjectIdentifier{2, 5, 29, 17}, Value: names}},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, key.Public(), key)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	file, err = format.Encode(key, leaf, nil, "segredo")
	if err != nil {
		t.Fatal(err)
	}
	return file, key
}

func endless(der []byte) []byte {
	tag, size, length, _ := header(der)
	if tag&constructed == 0 {
		return der
	}
	written := []byte{tag, longLength}
	for inside := der[size : size+length]; len(inside) > 0; {
		_, partSize, partLength, _ := header(inside)
		written = append(written, endless(inside[:partSize+partLength])...)
		inside = inside[partSize+partLength:]
	}
	return append(written, 0, 0)
}

func TestOpenReadsHolderFromEveryFormat(t *testing.T) {
	for name, format := range map[string]*pkcs12.Encoder{"rc2": pkcs12.LegacyRC2, "3des": pkcs12.LegacyDES, "aes": pkcs12.Modern} {
		file, _ := issued(t, format)
		for _, variant := range [][]byte{file, endless(file)} {
			found, err := open(variant, "segredo", []profile{company()})
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			got := found.holder
			if got.name != "Empresa Exemplo" || got.kind != "e-CNPJ" || *got.document != "12345678000195" || *got.responsibleDocument != "11122233344" ||
				got.responsibleBirth.Format(time.DateOnly) != "1980-02-01" || got.responsible != nil || serialOf(found.leaf) != "0ABC" {
				t.Errorf("%s: %+v", name, got)
			}
		}
	}
}

func TestOpenRefusals(t *testing.T) {
	file, _ := issued(t, pkcs12.LegacyDES)
	if _, err := open(file, "outra", nil); !fault.Is(err, codeWrongPassword) {
		t.Errorf("wrong password: %v", err)
	}
	for _, broken := range [][]byte{[]byte("texto"), {0x30}, file[:200]} {
		if _, err := open(broken, "segredo", nil); !fault.Is(err, codeInvalidFile) {
			t.Errorf("invalid file: %v", err)
		}
	}
}

func TestStoredCertificateSignsAndIsExported(t *testing.T) {
	file, key := issued(t, pkcs12.Modern)
	found, err := open(file, "segredo", nil)
	if err != nil {
		t.Fatal(err)
	}
	if found.holder.kind != unidentified || found.holder.document != nil {
		t.Errorf("without profile: %+v", found.holder)
	}
	made, err := signature(found.key, usualAlgorithm, []byte("dados"))
	sum := sha256.Sum256([]byte("dados"))
	if err != nil || rsa.VerifyPKCS1v15(&key.PublicKey, crypto.SHA256, sum[:], made) != nil {
		t.Errorf("signature: %v", err)
	}
	if _, err := signature(found.key, "md5", nil); !fault.Is(err, codeAlgorithm) {
		t.Errorf("algorithm: %v", err)
	}
	exported, password, err := rebuilt(found.key, found.chain)
	if err != nil || len(password) != 2*secretSize {
		t.Fatalf("export: %v", err)
	}
	again, err := open(exported, password, nil)
	if err != nil || again.chain[0] != base64.StdEncoding.EncodeToString(found.leaf.Raw) {
		t.Errorf("exported file: %v", err)
	}
}

func TestNoticeOnlyOncePerThreshold(t *testing.T) {
	now := time.Now()
	for _, one := range []struct {
		days      int
		notified  *int
		threshold int
		due       bool
	}{
		{40, nil, 0, false}, {30, nil, 30, true}, {20, number(30), 30, false}, {15, number(30), 15, true},
		{1, number(7), 1, true}, {0, number(1), 0, true}, {-3, number(0), 0, false},
	} {
		row := certificate{NotAfter: now.Add(time.Duration(one.days)*day + time.Minute), NotifiedDays: one.notified}
		threshold, _, due := row.notice(now)
		if threshold != one.threshold || due != one.due {
			t.Errorf("%d days: %d %v", one.days, threshold, due)
		}
	}
}
