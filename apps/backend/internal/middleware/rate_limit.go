package middleware

import (
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/httprate"
)

// ClientIPKey keys rate limits by the caller's IP address.
//
// In production the backend sits behind ingress-nginx, which learns the client address through proxy
// protocol and sets X-Real-IP itself, replacing any value the client sent. RemoteAddr there is the
// ingress pod, so keying on it would put every user in one bucket. Without the header (a local run),
// RemoteAddr is the client. If the backend were ever reachable without the ingress, a caller could
// pick its own X-Real-IP; keep it behind the ingress.
func ClientIPKey(r *http.Request) (string, error) {
	if ip := net.ParseIP(strings.TrimSpace(r.Header.Get("X-Real-IP"))); ip != nil {
		return ip.String(), nil
	}
	return httprate.KeyByIP(r)
}

// LimitByClientIP allows requestLimit requests per window from each client IP (see ClientIPKey).
func LimitByClientIP(requestLimit int, window time.Duration) func(http.Handler) http.Handler {
	return httprate.Limit(requestLimit, window, httprate.WithKeyFuncs(ClientIPKey))
}

// LimitPerURLParam allows requestLimit requests per window for each value of the named route parameter,
// such as one interview's invite token, wherever they come from. Use it on a route (chi's With), where the
// parameter is already known.
func LimitPerURLParam(param string, requestLimit int, window time.Duration) func(http.Handler) http.Handler {
	return httprate.Limit(requestLimit, window, httprate.WithKeyFuncs(func(r *http.Request) (string, error) {
		return chi.URLParam(r, param), nil
	}))
}
