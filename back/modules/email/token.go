package email

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"strings"
	"unicode"

	"github.com/google/uuid"

	"aphel/mailtext"
)

const (
	keySize       = 32
	idSize        = 16
	contentSize   = idSize + 2
	signatureSize = 16
	longestToken  = 128

	openMark = math.MaxUint16
	mostURLs = 500

	openPath  = "/e/o/"
	clickPath = "/e/c/"
	apiPrefix = "/api/v1"
)

type signer []byte

func newSigningKey() string {
	key := make([]byte, keySize)
	_, _ = rand.Read(key)
	return base64.RawURLEncoding.EncodeToString(key)
}

func readSigner(written string) signer {
	key, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(written))
	if err != nil || len(key) != keySize {
		return nil
	}
	return key
}

func (s signer) sign(content []byte) []byte {
	mac := hmac.New(sha256.New, s)
	mac.Write(content)
	return mac.Sum(nil)[:signatureSize]
}

type token struct {
	emailID  string
	position uint16
	content  []byte
	mark     []byte
}

func (s signer) token(emailID string, position uint16) string {
	id := uuid.MustParse(emailID)
	content := binary.BigEndian.AppendUint16(id[:], position)
	return base64.RawURLEncoding.EncodeToString(append(content, s.sign(content)...))
}

func readToken(written string) *token {
	written = strings.TrimSpace(written)
	if len(written) > longestToken {
		return nil
	}
	content, err := base64.RawURLEncoding.Strict().DecodeString(written)
	if err != nil || len(content) != contentSize+signatureSize {
		return nil
	}
	return &token{
		emailID: uuid.UUID(content[:idSize]).String(), position: binary.BigEndian.Uint16(content[idSize:contentSize]), content: content[:contentSize], mark: content[contentSize:],
	}
}

func (t *token) signedWith(key signer) bool { return hmac.Equal(t.mark, key.sign(t.content)) }

var (
	anchorTarget = regexp.MustCompile(`(?is)(<a\b[^>]*?\bhref\s*=\s*)("([^"]*)"|'([^']*)')`)
	bodyEnd      = regexp.MustCompile(`(?i)</\s*body\s*>`)
)

func trackable(address string) bool {
	lower := strings.ToLower(address)
	return (strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")) && !strings.ContainsFunc(address, unicode.IsSpace)
}

type tracker struct {
	key     signer
	base    string
	emailID string
	urls    []string
}

func (t *tracker) address(path string, position uint16) string {
	return mailtext.Escape(strings.TrimRight(t.base, "/") + apiPrefix + path + t.key.token(t.emailID, position))
}

func (t *tracker) rewrite(html string) string {
	positions := map[string]uint16{}
	return anchorTarget.ReplaceAllStringFunc(html, func(found string) string {
		parts := anchorTarget.FindStringSubmatch(found)
		address := mailtext.DecodeEntities(strings.TrimSpace(parts[3] + parts[4]))
		position, repeated := positions[address]
		if !trackable(address) || !repeated && len(t.urls) >= mostURLs {
			return found
		}
		if !repeated {
			position = uint16(len(t.urls))
			positions[address], t.urls = position, append(t.urls, address)
		}
		return parts[1] + `"` + t.address(clickPath, position) + `"`
	})
}

func (t *tracker) withPixel(html string) string {
	pixel := fmt.Sprintf(`<img src="%s" width="1" height="1" alt="" style="display:block;width:1px;height:1px;border:0">`, t.address(openPath, openMark))
	if place := bodyEnd.FindStringIndex(html); place != nil {
		return html[:place[0]] + pixel + html[place[0]:]
	}
	return html + pixel
}

func safeLocation(address string) bool {
	_, err := url.Parse(address)
	return err == nil && !strings.ContainsFunc(address, unicode.IsControl)
}
