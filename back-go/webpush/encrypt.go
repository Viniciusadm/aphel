package webpush

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"strings"

	"aphel/fault"
)

const (
	recordSize  = 4096
	saltLength  = 16
	mostContent = 3800
	lastRecord  = 0x02
)

func decode(text string) ([]byte, error) {
	return base64.RawURLEncoding.DecodeString(strings.TrimRight(text, "="))
}

func seal(receiver, secret, content []byte) ([]byte, error) {
	if len(content) > mostContent {
		return nil, fault.New(fault.Internal, "", "web push payload is too large")
	}
	private, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, fault.Wrap(err, "web push encryption failed")
	}
	salt := make([]byte, saltLength)
	rand.Read(salt)
	sealed, err := sealWith(private, salt, receiver, secret, content)
	if err != nil {
		return nil, fault.Wrap(err, "web push encryption failed")
	}
	return sealed, nil
}

func sealWith(private *ecdh.PrivateKey, salt, receiver, secret, content []byte) ([]byte, error) {
	peer, err := ecdh.P256().NewPublicKey(receiver)
	if err != nil {
		return nil, err
	}
	shared, err := private.ECDH(peer)
	if err != nil {
		return nil, err
	}
	sender := private.PublicKey().Bytes()
	material, err := hkdf.Key(sha256.New, shared, secret, "WebPush: info\x00"+string(receiver)+string(sender), 32)
	if err != nil {
		return nil, err
	}
	key, err := hkdf.Key(sha256.New, material, salt, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Key(sha256.New, material, salt, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	head := binary.BigEndian.AppendUint32(append([]byte{}, salt...), recordSize)
	head = append(append(head, byte(len(sender))), sender...)
	return gcm.Seal(head, nonce, append(append([]byte{}, content...), lastRecord), nil), nil
}
