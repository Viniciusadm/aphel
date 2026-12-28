package outbound

import (
	"context"
	"net"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"
)

const (
	lookupTime    = 5 * time.Second
	notHTTP       = "must be an absolute http(s) URL"
	notReachable  = "the host resolves to a private, loopback, link-local or reserved address"
	notResolved   = "the host could not be resolved"
	translated    = 12
	addressLength = 16
)

type Rejection struct {
	NotAllowed bool
	Message    string
}

func (r *Rejection) Error() string { return r.Message }

var (
	invalid = func(message string) error { return &Rejection{Message: message} }
	denied  = func(message string) error { return &Rejection{NotAllowed: true, Message: message} }

	closedNetworks = prefixes(
		"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "172.16.0.0/12", "192.0.0.0/24", "192.0.2.0/24",
		"192.168.0.0/16", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "224.0.0.0/4", "240.0.0.0/4",
		"::/96", "fc00::/7", "fe80::/10", "fec0::/10", "ff00::/8", "2001:db8::/32",
	)
	translation  = netip.MustParsePrefix("64:ff9b::/32")
	localEndings = []string{".localhost", ".local", ".internal"}
)

func prefixes(written ...string) []netip.Prefix {
	parsed := make([]netip.Prefix, len(written))
	for index, text := range written {
		parsed[index] = netip.MustParsePrefix(text)
	}
	return parsed
}

func Public(address netip.Addr) bool {
	address = address.Unmap().WithZone("")
	if translation.Contains(address) {
		whole := address.As16()
		embedded, _ := netip.AddrFromSlice(whole[translated:addressLength])
		return Public(embedded)
	}
	return address.IsValid() && !slices.ContainsFunc(closedNetworks, func(closed netip.Prefix) bool { return closed.Contains(address) })
}

func (p Policy) allows(address netip.Addr) bool { return p.AllowPrivate || Public(address) }

func (p Policy) Parse(written string) (*url.URL, error) {
	address, err := url.Parse(written)
	if err != nil {
		return nil, invalid(notHTTP)
	}
	host := strings.ToLower(strings.TrimRight(address.Hostname(), "."))
	literal, notLiteral := netip.ParseAddr(host)
	local := host == "localhost" || slices.ContainsFunc(localEndings, func(ending string) bool { return strings.HasSuffix(host, ending) })
	switch {
	case address.Scheme != "https" && address.Scheme != "http":
		return nil, invalid(notHTTP)
	case address.Scheme == "http" && p.RequireHTTPS:
		return nil, denied("only https URLs are allowed")
	case address.User != nil:
		return nil, invalid("must not contain credentials")
	case strings.Contains(written, "#"):
		return nil, invalid("must not contain a fragment")
	case host == "":
		return nil, invalid("must have a host")
	case notLiteral == nil && !p.allows(literal), local && !p.AllowPrivate:
		return nil, denied(notReachable)
	}
	return address, nil
}

func (p Policy) Check(ctx context.Context, written string) error {
	address, err := p.Parse(written)
	if err != nil {
		return err
	}
	_, err = p.resolve(ctx, address.Hostname())
	return err
}

func (p Policy) resolve(ctx context.Context, host string) ([]netip.Addr, error) {
	if literal, err := netip.ParseAddr(host); err == nil {
		if !p.allows(literal) {
			return nil, denied(notReachable)
		}
		return []netip.Addr{literal}, nil
	}
	ctx, cancel := context.WithTimeout(ctx, lookupTime)
	defer cancel()
	found, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil || len(found) == 0 {
		return nil, invalid(notResolved)
	}
	for _, address := range found {
		if !p.allows(address) {
			return nil, denied(notReachable)
		}
	}
	return found, nil
}
