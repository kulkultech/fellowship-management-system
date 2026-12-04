package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
)

func TestClientIPKey(t *testing.T) {
	cases := []struct {
		name, remote, realIP, want string
	}{
		{"behind ingress uses X-Real-IP", "10.0.3.7:41234", "203.0.113.9", "203.0.113.9"},
		{"no header uses RemoteAddr", "198.51.100.4:5000", "", "198.51.100.4"},
		{"garbage header falls back", "198.51.100.4:5000", "not-an-ip", "198.51.100.4"},
	}
	for _, c := range cases {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = c.remote
		if c.realIP != "" {
			r.Header.Set("X-Real-IP", c.realIP)
		}
		got, err := ClientIPKey(r)
		if err != nil || got != c.want {
			t.Errorf("%s: got %q, %v; want %q", c.name, got, err, c.want)
		}
	}
}

// Two clients behind the same ingress pod must not share a bucket.
func TestLimitByClientIP_SeparatesClientsBehindIngress(t *testing.T) {
	h := LimitByClientIP(2, time.Minute)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	send := func(ip string) int {
		r := httptest.NewRequest(http.MethodPost, "/", nil)
		r.RemoteAddr = "10.0.3.7:41234"
		r.Header.Set("X-Real-IP", ip)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	send("203.0.113.1")
	send("203.0.113.1")
	if code := send("203.0.113.1"); code != http.StatusTooManyRequests {
		t.Errorf("third request from one client: want 429, got %d", code)
	}
	if code := send("203.0.113.2"); code != http.StatusOK {
		t.Errorf("first request from another client: want 200, got %d", code)
	}
}

// Candidates behind one address (a campus lab) each get their own interview bucket.
func TestLimitPerURLParam_SeparatesInterviews(t *testing.T) {
	r := chi.NewRouter()
	r.With(LimitPerURLParam("inviteToken", 2, time.Minute)).Post("/interviews/{inviteToken}/tts",
		func(w http.ResponseWriter, _ *http.Request) {})
	send := func(token string) int {
		req := httptest.NewRequest(http.MethodPost, "/interviews/"+token+"/tts", nil)
		req.RemoteAddr = "10.0.3.7:41234"
		req.Header.Set("X-Real-IP", "203.0.113.1")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w.Code
	}
	send("aaa")
	send("aaa")
	if code := send("aaa"); code != http.StatusTooManyRequests {
		t.Errorf("third request for one interview: want 429, got %d", code)
	}
	if code := send("bbb"); code != http.StatusOK {
		t.Errorf("first request for another interview from the same IP: want 200, got %d", code)
	}
}
