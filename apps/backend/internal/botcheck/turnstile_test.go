package botcheck

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRequire(t *testing.T) {
	var gotForm map[string]string
	answer := `{"success":true}`
	status := http.StatusOK
	cf := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		gotForm = map[string]string{"secret": r.PostForm.Get("secret"), "response": r.PostForm.Get("response"), "remoteip": r.PostForm.Get("remoteip")}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(answer))
	}))
	defer cf.Close()

	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	ts := New("site-key", "secret-key", quiet)
	ts.verifyURL = cf.URL
	reached := 0
	h := ts.Require(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { reached++ }))
	send := func(token string) int {
		req := httptest.NewRequest(http.MethodPost, "/auth/forgot-password", strings.NewReader(`{}`))
		req.Header.Set("X-Real-IP", "203.0.113.7")
		if token != "" {
			req.Header.Set(TokenHeader, token)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}

	if code := send(""); code != http.StatusBadRequest || reached != 0 {
		t.Fatalf("no token: %d, reached %d; want 400 without reaching the handler", code, reached)
	}
	if code := send("good"); code != http.StatusOK || reached != 1 {
		t.Fatalf("valid token: %d, reached %d", code, reached)
	}
	if gotForm["secret"] != "secret-key" || gotForm["response"] != "good" || gotForm["remoteip"] != "203.0.113.7" {
		t.Errorf("sent %v to Cloudflare", gotForm)
	}
	answer = `{"success":false,"error-codes":["invalid-input-response"]}`
	if code := send("bad"); code != http.StatusBadRequest || reached != 1 {
		t.Fatalf("refused token: %d, reached %d", code, reached)
	}
	status, answer = http.StatusServiceUnavailable, "down"
	if code := send("any"); code != http.StatusOK || reached != 2 {
		t.Fatalf("Cloudflare down: %d, reached %d; want the request let through", code, reached)
	}
}

func TestOffWithoutBothKeys(t *testing.T) {
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	for _, keys := range [][2]string{{"", ""}, {"site", ""}, {"", "secret"}} {
		ts := New(keys[0], keys[1], quiet)
		if ts.Enabled() || ts.SiteKey() != "" {
			t.Errorf("keys %q: on, want off", keys)
		}
		reached := false
		ts.Require(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true })).
			ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/", nil))
		if !reached {
			t.Errorf("keys %q: blocked a request while off", keys)
		}
	}
	if ts := New("site", "secret", quiet); !ts.Enabled() || ts.SiteKey() != "site" {
		t.Error("both keys: want on, with the site key")
	}
}
