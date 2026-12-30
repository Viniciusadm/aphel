package webpush

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"aphel/fault"
)

const (
	defaultSubject = "mailto:webpush@aphel.invalid"

	keptFor       = 24 * time.Hour
	tokenLifetime = 12 * time.Hour
	sendTimeout   = 15 * time.Second

	PublicKeyLength = 65
	SecretLength    = 16
)

var services = []string{
	"fcm.googleapis.com", "android.googleapis.com", "push.services.mozilla.com", "push.apple.com", "notify.windows.com",
}

type Target struct {
	Endpoint string
	Key      string
	Secret   string
}

type Result int

const (
	Delivered Result = iota
	Gone
	Failed
)

var client = &http.Client{
	Timeout:       sendTimeout,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func KnownService(endpoint string) bool {
	rest, secure := strings.CutPrefix(endpoint, "https://")
	if !secure {
		return false
	}
	if end := strings.IndexAny(rest, "/?#"); end >= 0 {
		rest = rest[:end]
	}
	if strings.Contains(rest, "@") {
		return false
	}
	host, _, _ := strings.Cut(rest, ":")
	host = strings.ToLower(host)
	for _, known := range services {
		if host == known || strings.HasSuffix(host, "."+known) {
			return true
		}
	}
	return false
}

func Length(encoded string) int {
	content, err := decode(encoded)
	if err != nil {
		return -1
	}
	return len(content)
}

func subject(address string) string {
	if address = strings.TrimRight(strings.TrimSpace(address), "/"); strings.HasPrefix(address, "https://") {
		return address
	}
	return defaultSubject
}

func (k *Key) authorization(endpoint, address string, now time.Time) (string, error) {
	target, err := url.Parse(endpoint)
	if err != nil {
		return "", fault.New(fault.Internal, "", "invalid push endpoint")
	}
	claims, err := json.Marshal(map[string]any{"aud": target.Scheme + "://" + target.Host, "exp": now.Add(tokenLifetime).Unix(), "sub": subject(address)})
	if err != nil {
		return "", err
	}
	signed := base64.RawURLEncoding.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`)) + "." + base64.RawURLEncoding.EncodeToString(claims)
	signature, err := k.sign([]byte(signed))
	if err != nil {
		return "", err
	}
	return "vapid t=" + signed + "." + base64.RawURLEncoding.EncodeToString(signature) + ", k=" + k.Public(), nil
}

func (k *Key) Send(ctx context.Context, target Target, address string, content []byte) (Result, error) {
	if !KnownService(target.Endpoint) {
		return Gone, nil
	}
	receiver, keyErr := decode(target.Key)
	secret, secretErr := decode(target.Secret)
	if keyErr != nil || secretErr != nil {
		return Failed, fault.New(fault.Internal, "", "invalid push subscription key")
	}
	body, err := seal(receiver, secret, content)
	if err != nil {
		return Failed, err
	}
	authorization, err := k.authorization(target.Endpoint, address, time.Now())
	if err != nil {
		return Failed, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, target.Endpoint, bytes.NewReader(body))
	if err != nil {
		return Failed, err
	}
	for name, value := range map[string]string{
		"TTL": strconv.Itoa(int(keptFor.Seconds())), "Urgency": "normal", "Content-Encoding": "aes128gcm",
		"Content-Type": "application/octet-stream", "Authorization": authorization,
	} {
		request.Header.Set(name, value)
	}
	response, err := client.Do(request)
	if err != nil {
		return Failed, err
	}
	response.Body.Close()
	switch {
	case response.StatusCode >= 200 && response.StatusCode < 300:
		return Delivered, nil
	case response.StatusCode == http.StatusNotFound || response.StatusCode == http.StatusGone:
		return Gone, nil
	}
	return Failed, fmt.Errorf("push service answered %d", response.StatusCode)
}
