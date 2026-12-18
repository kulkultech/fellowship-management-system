// Package botcheck verifies Cloudflare Turnstile tokens, the invisible "are you human" check on the forms
// that create accounts or send email.
package botcheck

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/kulkul/backend/internal/httpx"
)

// TokenHeader carries the Turnstile token from the page to the API.
const TokenHeader = "X-Turnstile-Token"

const siteverifyURL = "https://challenges.cloudflare.com/turnstile/v0/siteverify"

// Turnstile checks tokens against Cloudflare. With no keys it is off and lets every request through,
// as in local development.
type Turnstile struct {
	siteKey   string
	secretKey string
	verifyURL string
	client    *http.Client
	logger    *slog.Logger
}

// New returns a Turnstile check. It is on only when both keys are set: a secret without a site key
// would refuse every form, because the page can't get a token.
func New(siteKey, secretKey string, logger *slog.Logger) *Turnstile {
	if logger == nil {
		logger = slog.Default()
	}
	siteKey, secretKey = strings.TrimSpace(siteKey), strings.TrimSpace(secretKey)
	if (siteKey == "") != (secretKey == "") {
		logger.Warn("botcheck: Turnstile is off: set both TURNSTILE_SITE_KEY and TURNSTILE_SECRET_KEY")
		siteKey, secretKey = "", ""
	}
	return &Turnstile{
		siteKey:   siteKey,
		secretKey: secretKey,
		verifyURL: siteverifyURL,
		client:    &http.Client{Timeout: 10 * time.Second},
		logger:    logger,
	}
}

// Enabled reports whether tokens are checked.
func (t *Turnstile) Enabled() bool { return t != nil && t.secretKey != "" }

// SiteKey is the public key the page needs to show the check ("" when off).
func (t *Turnstile) SiteKey() string {
	if !t.Enabled() {
		return ""
	}
	return t.siteKey
}

// errUnavailable means Cloudflare couldn't be asked; the caller lets the request through.
type errUnavailable struct{ err error }

func (e errUnavailable) Error() string { return "turnstile unavailable: " + e.err.Error() }

// Verify asks Cloudflare whether the token is valid. It returns false with the error codes Cloudflare
// gave, or an errUnavailable when Cloudflare couldn't answer.
func (t *Turnstile) Verify(ctx context.Context, token, remoteIP string) (bool, error) {
	form := url.Values{"secret": {t.secretKey}, "response": {token}}
	if remoteIP != "" {
		form.Set("remoteip", remoteIP)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.verifyURL, strings.NewReader(form.Encode()))
	if err != nil {
		return false, errUnavailable{err}
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := t.client.Do(req)
	if err != nil {
		return false, errUnavailable{err}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false, errUnavailable{fmt.Errorf("siteverify answered %d", resp.StatusCode)}
	}
	var out struct {
		Success    bool     `json:"success"`
		ErrorCodes []string `json:"error-codes"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return false, errUnavailable{err}
	}
	if !out.Success {
		return false, fmt.Errorf("turnstile refused the token: %s", strings.Join(out.ErrorCodes, ", "))
	}
	return true, nil
}

// Require lets a request through only with a valid token in TokenHeader. If Cloudflare can't be reached,
// it lets the request through and logs it, so an outage there doesn't stop sign-ups; the rate limits on
// these routes still apply.
func (t *Turnstile) Require(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !t.Enabled() {
			next.ServeHTTP(w, r)
			return
		}
		ip := clientIP(r)
		token := strings.TrimSpace(r.Header.Get(TokenHeader))
		if token == "" {
			t.logger.Warn("botcheck: request without a Turnstile token", slog.String("path", r.URL.Path), slog.String("ip", ip))
			httpx.Error(w, http.StatusBadRequest, "The bot check didn't finish. Please wait a moment and try again.")
			return
		}
		ok, err := t.Verify(r.Context(), token, ip)
		if _, down := err.(errUnavailable); down {
			t.logger.Warn("botcheck: could not reach Turnstile; letting the request through", slog.Any("error", err))
			next.ServeHTTP(w, r)
			return
		}
		if !ok {
			t.logger.Warn("botcheck: Turnstile refused a request", slog.String("path", r.URL.Path), slog.String("ip", ip), slog.Any("error", err))
			httpx.Error(w, http.StatusBadRequest, "The bot check failed. Please refresh the page and try again.")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// SiteKeyHandler answers the page's question "which Turnstile key, if any?" with {"site_key": "..."}.
func (t *Turnstile) SiteKeyHandler(w http.ResponseWriter, _ *http.Request) {
	httpx.JSON(w, http.StatusOK, map[string]string{"site_key": t.SiteKey()})
}

// clientIP is the visitor's address for Cloudflare: X-Real-IP from the proxy in front, else the
// connection's. (The rate limiter's key shortens IPv6 addresses, so it can't be reused here.)
func clientIP(r *http.Request) string {
	if ip := net.ParseIP(strings.TrimSpace(r.Header.Get("X-Real-IP"))); ip != nil {
		return ip.String()
	}
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return host
	}
	return ""
}
