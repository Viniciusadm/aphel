package server

import (
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"aphel/auth"
	"aphel/clock"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/limit"
	"aphel/organization"
)

const (
	requestIDHeader     = "X-Request-Id"
	requestedWithHeader = "X-Requested-With"
	requestedWith       = "aphel"
	hooksPrefix         = "/api/v1/hooks/"
	publicPrefix        = "/api/v1/public/"
	tokenLimitScope     = "api_token"

	CodeCSRF = "csrf_header_missing"
)

type recorder struct {
	http.ResponseWriter
	status int
}

func (r *recorder) WriteHeader(status int) {
	if r.status == 0 {
		r.status = status
	}
	r.ResponseWriter.WriteHeader(status)
}

func (r *recorder) Write(content []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	return r.ResponseWriter.Write(content)
}

func (r *recorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

func identified(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get(requestIDHeader)
		if id == "" {
			id = clock.NewID()
			r.Header.Set(requestIDHeader, id)
		}
		w.Header().Set(requestIDHeader, id)
		started, answer := time.Now(), &recorder{ResponseWriter: w}
		next.ServeHTTP(answer, r)
		slog.DebugContext(r.Context(), "request", "method", r.Method, "path", r.URL.Path, "status", answer.status, "took", time.Since(started), "request_id", id)
	})
}

func recovered(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if cause := recover(); cause != nil && cause != http.ErrAbortHandler {
				httpapi.Fail(w, r, fault.Newf(fault.Internal, "", "panic: %v", cause))
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func crossOrigin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := w.Header()
		header.Set("Access-Control-Allow-Origin", "*")
		if r.Method == http.MethodOptions {
			header.Set("Vary", "origin, access-control-request-method, access-control-request-headers")
			header.Set("Access-Control-Allow-Methods", "*")
			header.Set("Access-Control-Allow-Headers", "*")
			header.Set("Content-Length", "0")
			w.WriteHeader(http.StatusOK)
			return
		}
		header.Set("Access-Control-Expose-Headers", "*")
		next.ServeHTTP(w, r)
	})
}

func tokenLimited(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, bearer := httpapi.BearerToken(r)
		if !bearer {
			next.ServeHTTP(w, r)
			return
		}
		decision, err := hitToken(r, token)
		if err != nil {
			httpapi.Fail(w, r, err)
			return
		}
		w.Header().Set("X-Ratelimit-Limit", strconv.Itoa(decision.Limit))
		w.Header().Set("X-Ratelimit-Remaining", strconv.Itoa(decision.Remaining))
		w.Header().Set("X-Ratelimit-Reset", strconv.Itoa(int(math.Ceil(decision.Reset.Seconds()))))
		if !decision.Allowed {
			httpapi.Fail(w, r, decision.Rejection("too many requests for this API token, try again later"))
			return
		}
		next.ServeHTTP(w, r)
	})
}

func hitToken(r *http.Request, token string) (limit.Decision, error) {
	config, err := organization.Configuration(r.Context())
	if err != nil {
		return limit.Decision{}, err
	}
	limiter := limit.Limiter{Scope: tokenLimitScope, Limit: int(config.Tokens.Limit), Window: config.Tokens.Every()}
	return limiter.Hit(r.Context(), auth.TokenDigest(token))
}

func sameSite(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if changesData(r) && !strings.EqualFold(strings.TrimSpace(r.Header.Get(requestedWithHeader)), requestedWith) {
			httpapi.Fail(w, r, fault.New(fault.Forbidden, CodeCSRF, "requests that change data must send the X-Requested-With: aphel header"))
			return
		}
		next.ServeHTTP(w, r)
	})
}

func changesData(r *http.Request) bool {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	}
	_, bearer := httpapi.BearerToken(r)
	return !bearer && !strings.HasPrefix(r.URL.Path, publicPrefix) && !strings.HasPrefix(r.URL.Path, hooksPrefix)
}
