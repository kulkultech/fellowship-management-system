package handler_test

import (
	"context"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/kulkul/backend/internal/auth"
	"github.com/kulkul/backend/internal/email"
	"github.com/kulkul/backend/internal/handler"
	"github.com/kulkul/backend/internal/repository"
)

// countingEmail counts the sign-up emails the handler sends.
type countingEmail struct {
	email.Service
	mu                       sync.Mutex
	activation, registration int
}

func (c *countingEmail) SendAccountActivationEmail(_, _, _ string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.activation++
	return nil
}

func (c *countingEmail) SendRegistrationEmail(_, _, _, _ string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.registration++
	return nil
}

func newSpamTestHandler() (*handler.AuthHandler, *repository.UserRepository, *repository.OrgRepository, *countingEmail) {
	userRepo := repository.NewUserRepository(nil)
	orgRepo := repository.NewOrgRepository(nil)
	mail := &countingEmail{}
	authSvc := auth.NewService("test-secret-key-32characters-long!!", time.Hour)
	return handler.NewAuthHandler(userRepo, orgRepo, authSvc, mail, time.Hour, false, "", "http://localhost:5173"), userRepo, orgRepo, mail
}

func TestRegisterCompany_HoneypotCreatesNothing(t *testing.T) {
	h, userRepo, orgRepo, mail := newSpamTestHandler()

	w := postJSON(t, h.RegisterCompany, "/api/v1/auth/register-company", map[string]string{
		"company_name": "eejJufLAUYGTvdLL", "company_slug": "eejjuflauygtvdll", "admin_name": "xqPzR",
		"admin_email": "victim@example.com", "admin_password": "Abcdef123", "website": "http://spam.example",
	}, nil)
	if w.Code != http.StatusCreated {
		t.Fatalf("bot should see a normal success, got %d: %s", w.Code, w.Body.String())
	}
	if org, _ := orgRepo.GetBySlug(context.Background(), "eejjuflauygtvdll"); org != nil {
		t.Fatalf("honeypot submission must not create a company")
	}
	if u, _ := userRepo.GetByEmail(context.Background(), "victim@example.com"); u != nil {
		t.Fatalf("honeypot submission must not create a user")
	}
	if mail.activation+mail.registration != 0 {
		t.Fatalf("honeypot submission must not send email, sent %d", mail.activation+mail.registration)
	}
}

func TestRegisterCandidate_HoneypotCreatesNothing(t *testing.T) {
	h, userRepo, _, mail := newSpamTestHandler()

	w := postJSON(t, h.RegisterCandidate, "/api/v1/auth/register-candidate", map[string]string{
		"name": "xqPzR", "email": "victim@example.com", "password": "Abcdef123", "website": "x",
	}, nil)
	if w.Code != http.StatusCreated {
		t.Fatalf("bot should see a normal success, got %d: %s", w.Code, w.Body.String())
	}
	if u, _ := userRepo.GetByEmail(context.Background(), "victim@example.com"); u != nil {
		t.Fatalf("honeypot submission must not create a user")
	}
	if mail.activation != 0 {
		t.Fatalf("honeypot submission must not send email")
	}
}

func TestRegisterCompany_NewAdminNeedsPassword(t *testing.T) {
	h, userRepo, orgRepo, mail := newSpamTestHandler()

	w := postJSON(t, h.RegisterCompany, "/api/v1/auth/register-company", map[string]string{
		"company_name": "No Pass Co", "company_slug": "no-pass-co", "admin_name": "Someone",
		"admin_email": "stranger@example.com",
	}, nil)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("want 400 without a password, got %d: %s", w.Code, w.Body.String())
	}
	if org, _ := orgRepo.GetBySlug(context.Background(), "no-pass-co"); org != nil {
		t.Fatalf("no company should be created")
	}
	if u, _ := userRepo.GetByEmail(context.Background(), "stranger@example.com"); u != nil {
		t.Fatalf("no user should be created")
	}
	if mail.activation+mail.registration != 0 {
		t.Fatalf("no email should be sent")
	}
}

func TestRegisterCompany_NewAdminGetsOneEmail(t *testing.T) {
	h, _, _, mail := newSpamTestHandler()

	w := postJSON(t, h.RegisterCompany, "/api/v1/auth/register-company", map[string]string{
		"company_name": "Real Co", "company_slug": "real-co", "admin_name": "Real Admin",
		"admin_email": "admin@real.example", "admin_password": "Abcdef123",
	}, nil)
	if w.Code != http.StatusCreated {
		t.Fatalf("want 201, got %d: %s", w.Code, w.Body.String())
	}
	if mail.activation != 1 || mail.registration != 0 {
		t.Fatalf("want only the activation email, got activation=%d registration=%d", mail.activation, mail.registration)
	}
}
