package outbound

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func TestPublicAddresses(t *testing.T) {
	for address, public := range map[string]bool{
		"8.8.8.8": true, "2606:4700::1111": true, "64:ff9b::808:808": true, "172.32.0.1": true,
		"127.0.0.1": false, "10.1.2.3": false, "169.254.169.254": false, "100.64.0.1": false, "192.0.0.8": false, "198.19.0.1": false,
		"0.1.2.3": false, "255.255.255.255": false, "::1": false, "::ffff:10.0.0.1": false, "64:ff9b::7f00:1": false, "fd00::1": false,
		"fe80::1%eth0": false, "ff02::1": false, "::127.0.0.1": false,
	} {
		if Public(netip.MustParseAddr(address)) != public {
			t.Errorf("%s: public should be %v", address, public)
		}
	}
}

func TestParseRefusesUnsafeAddresses(t *testing.T) {
	for written, problem := range map[string]string{
		"https://example.com/x":    "",
		"http://example.com":       "only https URLs are allowed",
		"ftp://example.com":        notHTTP,
		"/relative":                notHTTP,
		"https://a:b@example.com":  "must not contain credentials",
		"https://example.com/#a":   "must not contain a fragment",
		"https:///path":            "must have a host",
		"https://LOCALHOST.":       notReachable,
		"https://db.internal":      notReachable,
		"https://[::1]:8443/":      notReachable,
		"https://192.168.0.1/hook": notReachable,
	} {
		_, err := Policy{RequireHTTPS: true}.Parse(written)
		if (err == nil) != (problem == "") || err != nil && err.Error() != problem {
			t.Errorf("%s: %v instead of %q", written, err, problem)
		}
	}
}

func TestSend(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/moved":
			http.Redirect(w, r, "/", http.StatusFound)
		case "/slow":
			time.Sleep(300 * time.Millisecond)
		case "/long":
			io.WriteString(w, strings.Repeat("a", LongestReply-1)+"é")
		default:
			content, _ := io.ReadAll(r.Body)
			io.WriteString(w, r.Method+" "+r.Header.Get("Content-Type")+" "+r.Header.Get("X-Extra")+" "+r.UserAgent()+" "+string(content))
		}
	}))
	defer server.Close()
	open := Policy{AllowPrivate: true, Timeout: 100 * time.Millisecond}
	post := Request{URL: server.URL, Method: http.MethodPost, Body: "{}", Headers: []Header{{"X-Extra", "1"}, {"User-Agent", "x"}, {"Host", "y"}}}
	if reply := open.Send(context.Background(), post); !reply.Succeeded() || *reply.Body != "POST application/json 1 Aphel/1.0 {}" {
		t.Errorf("%+v", reply)
	}
	if reply := open.Send(context.Background(), Request{URL: server.URL + "/moved", Method: http.MethodGet}); reply.Succeeded() || *reply.Status != http.StatusFound {
		t.Errorf("a redirect was followed: %+v", reply)
	}
	if reply := open.Send(context.Background(), Request{URL: server.URL + "/long", Method: http.MethodGet}); len(*reply.Body) != LongestReply-1 {
		t.Errorf("read %d bytes", len(*reply.Body))
	}
	if reply := open.Send(context.Background(), Request{URL: server.URL + "/slow", Method: http.MethodGet}); reply.Error == nil || *reply.Error != "timed out after 0 s" {
		t.Errorf("%+v", reply)
	}
	if reply := (Policy{Timeout: time.Second}).Send(context.Background(), post); reply.Error == nil || *reply.Error != "URL not allowed: "+notReachable {
		t.Errorf("a private address was reached: %+v", reply)
	}
	if _, err := (Policy{Timeout: time.Second}).Client().Get(server.URL); err == nil {
		t.Error("the client reached a private address")
	}
	address := server.URL
	server.Close()
	if reply := open.Send(context.Background(), Request{URL: address, Method: http.MethodGet}); reply.Error == nil || *reply.Error != "could not connect to the endpoint" {
		t.Errorf("%+v", reply)
	}
}
