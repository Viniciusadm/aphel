package httpapi

import (
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strings"
)

const longestAgent = 255

type Proxies []netip.Prefix

func ParseProxies(value string) Proxies {
	var trusted Proxies
	for entry := range strings.SplitSeq(value, ",") {
		if entry = strings.TrimSpace(entry); entry == "" {
			continue
		}
		if address, err := netip.ParseAddr(entry); err == nil {
			trusted = append(trusted, netip.PrefixFrom(address, address.BitLen()))
			continue
		}
		network, err := netip.ParsePrefix(entry)
		if err != nil {
			slog.Warn("ignored invalid HTTP_TRUSTED_PROXIES entry", "entry", entry)
			continue
		}
		trusted = append(trusted, network.Masked())
	}
	return trusted
}

func (p Proxies) trust(address netip.Addr) bool {
	for _, network := range p {
		if network.Contains(address) {
			return true
		}
	}
	return false
}

func (p Proxies) ClientIP(r *http.Request) *string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return nil
	}
	peer, err := netip.ParseAddr(host)
	if err != nil {
		return nil
	}
	found := p.resolve(peer.Unmap().WithZone(""), r.Header.Values("X-Forwarded-For")).String()
	return &found
}

func (p Proxies) resolve(peer netip.Addr, headers []string) netip.Addr {
	if !p.trust(peer) {
		return peer
	}
	var forwarded []netip.Addr
	for entry := range strings.SplitSeq(strings.Join(headers, ","), ",") {
		if address, err := netip.ParseAddr(strings.TrimSpace(entry)); err == nil {
			forwarded = append(forwarded, address.Unmap())
		}
	}
	for index := len(forwarded) - 1; index >= 0; index-- {
		if !p.trust(forwarded[index]) {
			return forwarded[index]
		}
	}
	if len(forwarded) > 0 {
		return forwarded[0]
	}
	return peer
}

func UserAgent(r *http.Request) *string {
	if len(r.Header.Values("User-Agent")) == 0 {
		return nil
	}
	characters := []rune(r.UserAgent())
	agent := string(characters[:min(len(characters), longestAgent)])
	return &agent
}

func BearerToken(r *http.Request) (string, bool) {
	scheme, token, found := strings.Cut(strings.TrimSpace(r.Header.Get("Authorization")), " ")
	return strings.TrimSpace(token), found && strings.EqualFold(scheme, "bearer")
}
