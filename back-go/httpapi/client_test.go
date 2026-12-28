package httpapi

import (
	"net/http/httptest"
	"testing"
)

func TestClientIP(t *testing.T) {
	trusted := ParseProxies("10.0.0.0/8, 192.168.1.1, broken")
	for _, example := range []struct{ peer, forwarded, want string }{
		{"203.0.113.9:5", "1.1.1.1", "203.0.113.9"},
		{"10.0.0.1:5", "8.8.8.8, 1.1.1.1, 10.2.2.2", "1.1.1.1"},
		{"192.168.1.1:5", "", "192.168.1.1"},
		{"10.0.0.1:5", "10.3.3.3, 10.2.2.2", "10.3.3.3"},
		{"[::ffff:10.0.0.1]:5", "2.2.2.2", "2.2.2.2"},
	} {
		request := httptest.NewRequest("GET", "/", nil)
		request.RemoteAddr = example.peer
		if example.forwarded != "" {
			request.Header.Set("X-Forwarded-For", example.forwarded)
		}
		if got := trusted.ClientIP(request); got == nil || *got != example.want {
			t.Errorf("%+v: got %v", example, got)
		}
	}
}
