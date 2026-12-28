package webpush

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"log/slog"
	"strings"
	"sync"

	"aphel/fault"
	"aphel/secrets"
	"aphel/tenant"
)

var storedKey = secrets.Key{OwnerType: "web_push", OwnerID: "vapid", Name: "private_key_pkcs8"}

type Key struct {
	private *ecdsa.PrivateKey
	public  string
}

type kept struct {
	sync.Mutex
	key *Key
}

func (c *kept) usable() bool {
	return c.key != nil
}

var keys = tenant.NewLocal(func() *kept { return &kept{} })

func (k *Key) Public() string { return k.public }

func (k *Key) sign(message []byte) ([]byte, error) {
	digest := sha256.Sum256(message)
	first, second, err := ecdsa.Sign(rand.Reader, k.private, digest[:])
	if err != nil {
		return nil, fault.Wrap(err, "VAPID signature failed")
	}
	signature := make([]byte, 64)
	first.FillBytes(signature[:32])
	second.FillBytes(signature[32:])
	return signature, nil
}

func parseKey(encoded string) (*Key, error) {
	content, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encoded))
	if err != nil {
		return nil, fault.New(fault.Internal, "", "stored VAPID key is not valid base64")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(content)
	private, known := parsed.(*ecdsa.PrivateKey)
	if err != nil || !known || private.Curve != elliptic.P256() {
		return nil, fault.New(fault.Internal, "", "stored VAPID key is invalid")
	}
	public, err := private.PublicKey.Bytes()
	if err != nil {
		return nil, fault.New(fault.Internal, "", "stored VAPID key is invalid")
	}
	return &Key{private, base64.RawURLEncoding.EncodeToString(public)}, nil
}

func generate() (string, error) {
	private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", fault.Wrap(err, "VAPID key generation failed")
	}
	content, err := x509.MarshalPKCS8PrivateKey(private)
	if err != nil {
		return "", fault.Wrap(err, "VAPID key generation failed")
	}
	return base64.StdEncoding.EncodeToString(content), nil
}

func InstallationKey(ctx context.Context) (*Key, error) {
	known, err := tenant.Hold(ctx, keys, (*kept).usable)
	if err != nil {
		return nil, err
	}
	defer known.Unlock()
	if !known.usable() {
		known.key, err = loadOrCreate(ctx)
	}
	return known.key, err
}

func loadOrCreate(ctx context.Context) (*Key, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	stored, err := secrets.RevealInstallation(ctx, db, storedKey)
	if err != nil {
		return nil, err
	}
	if stored != nil {
		return parseKey(*stored)
	}
	generated, err := generate()
	if err != nil {
		return nil, err
	}
	added, err := secrets.StoreInstallationIfAbsent(ctx, db, storedKey, generated)
	if err != nil {
		return nil, err
	}
	if added {
		slog.InfoContext(ctx, "generated the installation VAPID key pair for web push")
		return parseKey(generated)
	}
	if stored, err = secrets.RevealInstallation(ctx, db, storedKey); err != nil {
		return nil, err
	}
	if stored == nil {
		return nil, fault.New(fault.Internal, "", "VAPID key could not be stored")
	}
	return parseKey(*stored)
}
