package quotes

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"strings"

	"aphel/contracts/site"
	"aphel/fault"
	"aphel/secrets"
)

const (
	keySize       = 32
	publicSize    = 16
	signatureSize = 16
	longestToken  = 64
)

var linkKey = secrets.Key{OwnerType: "quote_links", OwnerID: "default", Name: "token_key"}

type signer []byte

func readSigner(ctx context.Context) (signer, error) {
	written, err := secrets.Reveal(ctx, linkKey)
	if err != nil || written == nil {
		return nil, err
	}
	read, err := base64.RawURLEncoding.Strict().DecodeString(strings.TrimSpace(*written))
	if err != nil || len(read) != keySize {
		return nil, nil
	}
	return read, nil
}

func ensureSigner(ctx context.Context) (signer, error) {
	known, err := readSigner(ctx)
	if err != nil || known != nil {
		return known, err
	}
	created := make([]byte, keySize)
	_, _ = rand.Read(created)
	if _, err := secrets.StoreIfAbsent(ctx, linkKey, base64.RawURLEncoding.EncodeToString(created)); err != nil {
		return nil, err
	}
	known, err = readSigner(ctx)
	if err == nil && known == nil {
		err = fault.New(fault.Internal, "", "generated quote link key is invalid")
	}
	return known, err
}

func (s signer) sign(content []byte) []byte {
	mac := hmac.New(sha256.New, s)
	mac.Write(content)
	return mac.Sum(nil)[:signatureSize]
}

func (s signer) link(ctx context.Context, publicKey string) (string, error) {
	content, err := hex.DecodeString(publicKey)
	if err != nil || len(content) != publicSize {
		return "", fault.New(fault.Internal, "", "invalid quote public key")
	}
	base, err := site.PublicToolsURL(ctx)
	return base + "/quote/" + base64.RawURLEncoding.EncodeToString(append(content, s.sign(content)...)), err
}

func newPublicKey() string {
	content := make([]byte, publicSize)
	_, _ = rand.Read(content)
	return hex.EncodeToString(content)
}

func (q *quote) url(ctx context.Context) (*string, error) {
	if q.PublicKey == nil {
		return nil, nil
	}
	signs, err := readSigner(ctx)
	if err != nil || signs == nil {
		return nil, err
	}
	link, err := signs.link(ctx, *q.PublicKey)
	return &link, err
}

func fromToken(ctx context.Context, written string) (*quote, error) {
	written = strings.TrimSpace(written)
	content, err := base64.RawURLEncoding.Strict().DecodeString(written)
	if err != nil || len(written) > longestToken || len(content) != publicSize+signatureSize {
		return nil, missing()
	}
	public, signature := content[:publicSize], content[publicSize:]
	found, err := anyQuote(ctx, "public_key", hex.EncodeToString(public))
	if err != nil {
		return nil, err
	}
	signs, err := readSigner(ctx)
	if err != nil {
		return nil, err
	}
	if signs == nil || !hmac.Equal(signature, signs.sign(public)) {
		return nil, missing()
	}
	return found, nil
}
