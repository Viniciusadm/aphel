package main

import (
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"
)

func authenticatorCode(name string, variables map[string]string) (string, bool) {
	name, written, _ := strings.Cut(name, ":")
	shift, _ := strconv.ParseInt(written, 10, 64)
	secret, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(variables[name])
	if err != nil || len(secret) == 0 {
		return "", false
	}
	digest := hmac.New(sha1.New, secret)
	digest.Write(binary.BigEndian.AppendUint64(nil, uint64(time.Now().Unix()/30+shift)))
	sum := digest.Sum(nil)
	return fmt.Sprintf("%06d", binary.BigEndian.Uint32(sum[sum[len(sum)-1]&0xf:])&0x7fffffff%1_000_000), true
}

func linkParameter(link, name string) (string, error) {
	parsed, err := url.Parse(link)
	if err != nil {
		return "", err
	}
	if name == "" {
		return path.Base(parsed.Path), nil
	}
	if value := parsed.Query().Get(name); value != "" {
		return value, nil
	}
	return "", fmt.Errorf("no %s in the link", name)
}
