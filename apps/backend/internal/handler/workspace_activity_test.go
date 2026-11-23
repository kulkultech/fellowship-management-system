package handler_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/kulkul/backend/internal/auth"
	"github.com/kulkul/backend/internal/handler"
	"github.com/kulkul/backend/internal/middleware"
	"github.com/kulkul/backend/internal/model"
	"github.com/kulkul/backend/internal/repository"
)

func TestWorkspaceActivityAndProgramAnalytics(t *testing.T) {
	ctx := context.Background()
	userRepo := repository.NewUserRepository(nil)
	orgRepo := repository.NewOrgRepository(nil)
	programRepo := repository.NewProgramRepository(nil)
	applicantRepo := repository.NewApplicantRepository(nil)
	mentorRepo := repository.NewMentorRepository(nil)
	sessionRepo := repository.NewSessionRepository(nil, applicantRepo)
	analyticsRepo := repository.NewAnalyticsRepository(nil)

	org, _ := orgRepo.Register(ctx, "analytics-org", "Analytics Org", "admin@analytics.test", "", model.OrgStatusApproved)
	otherOrg, _ := orgRepo.Register(ctx, "other-org", "Other Org", "admin@other.test", "", model.OrgStatusApproved)
	admin, _ := userRepo.Create(ctx, "admin@analytics.test", "hash", "Admin", model.RoleOrgAdmin, &org.ID)
	outsider, _ := userRepo.Create(ctx, "admin@other.test", "hash", "Other Admin", model.RoleOrgAdmin, &otherOrg.ID)
	program, _ := programRepo.Create(ctx, &model.Program{OrganizationID: org.ID, Slug: "analytics-2026", Name: "Analytics 2026"})
	fellowUser, _ := userRepo.Create(ctx, "fellow@student.test", "hash", "Fellow", model.RoleCandidate, nil)
	if _, _, err := applicantRepo.CreateOrGet(ctx, &model.Applicant{
		OrganizationID: org.ID, ProgramID: program.ID, Email: fellowUser.Email, FullName: "Fellow", CurrentStage: model.StageApprovedForLive,
	}); err != nil {
		t.Fatalf("create fellow: %v", err)
	}
	applicantUser, _ := userRepo.Create(ctx, "applicant@student.test", "hash", "Applicant", model.RoleCandidate, nil)
	if _, _, err := applicantRepo.CreateOrGet(ctx, &model.Applicant{
		OrganizationID: org.ID, ProgramID: program.ID, Email: applicantUser.Email, FullName: "Applicant", CurrentStage: model.StageTestInProgress,
	}); err != nil {
		t.Fatalf("create applicant: %v", err)
	}
	session, err := sessionRepo.CreateSession(ctx, &model.ProgramSession{
		ProgramID: program.ID, Title: "Week 1", SessionType: "live_lecture",
		StartTime: time.Now().Add(-time.Hour), EndTime: time.Now().Add(time.Hour),
	})
	if err != nil {
		t.Fatalf("create session: %v", err)
	}

	sessionHandler := handler.NewSessionHandler(sessionRepo, programRepo, applicantRepo, mentorRepo, userRepo).WithActivity(analyticsRepo)
	analyticsHandler := handler.NewAnalyticsHandler(analyticsRepo, programRepo, mentorRepo, sessionRepo)
	r := chi.NewRouter()
	r.Post("/sessions/{sessionId}/activity", sessionHandler.RecordWorkspaceActivity)
	r.Get("/programs/{programId}/analytics", analyticsHandler.GetProgramAnalytics)

	asUser := func(u *model.User) *auth.Claims {
		return &auth.Claims{UserID: u.ID, Email: u.Email, Role: u.Role, OrganizationID: u.OrganizationID}
	}
	post := func(claims *auth.Claims, sessionID uuid.UUID, body string) int {
		req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/sessions/%s/activity", sessionID), strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req = req.WithContext(middleware.WithUser(req.Context(), claims))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec.Code
	}

	t.Run("a fellow records joining and a failed code run", func(t *testing.T) {
		if code := post(asUser(fellowUser), session.ID, `{"kind":"join"}`); code != http.StatusNoContent {
			t.Fatalf("join: got %d", code)
		}
		if code := post(asUser(fellowUser), session.ID, `{"kind":"code_run","language":"Java","ok":false}`); code != http.StatusNoContent {
			t.Fatalf("code run: got %d", code)
		}
		got := analyticsRepo.RecordedActivity()
		if len(got) != 2 {
			t.Fatalf("recorded %d events, want 2", len(got))
		}
		run := got[1]
		if run.Kind != repository.WorkspaceActivityCodeRun || run.Language != "java" || run.OK || run.ProgramID != program.ID || run.Role != model.RoleCandidate {
			t.Fatalf("unexpected code run record: %+v", run)
		}
	})

	t.Run("bad requests are refused", func(t *testing.T) {
		if code := post(asUser(fellowUser), session.ID, `{"kind":"delete_everything"}`); code != http.StatusBadRequest {
			t.Fatalf("unknown kind: got %d", code)
		}
		if code := post(asUser(fellowUser), session.ID, `{"kind":"code_run"}`); code != http.StatusBadRequest {
			t.Fatalf("code run without language: got %d", code)
		}
		if code := post(asUser(fellowUser), uuid.New(), `{"kind":"join"}`); code != http.StatusNotFound {
			t.Fatalf("unknown session: got %d", code)
		}
	})

	t.Run("people outside the program cannot record activity", func(t *testing.T) {
		before := len(analyticsRepo.RecordedActivity())
		if code := post(asUser(applicantUser), session.ID, `{"kind":"join"}`); code != http.StatusForbidden {
			t.Fatalf("applicant not yet admitted: got %d", code)
		}
		if code := post(asUser(outsider), session.ID, `{"kind":"join"}`); code != http.StatusForbidden {
			t.Fatalf("admin of another organization: got %d", code)
		}
		if after := len(analyticsRepo.RecordedActivity()); after != before {
			t.Fatalf("refused requests were recorded (%d -> %d)", before, after)
		}
	})

	get := func(claims *auth.Claims) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/programs/%s/analytics", program.ID), nil)
		req = req.WithContext(middleware.WithUser(req.Context(), claims))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec
	}

	t.Run("the program's admin sees its analytics", func(t *testing.T) {
		rec := get(asUser(admin))
		if rec.Code != http.StatusOK {
			t.Fatalf("got %d: %s", rec.Code, rec.Body.String())
		}
		var stats repository.ProgramAnalytics
		if err := json.Unmarshal(rec.Body.Bytes(), &stats); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if stats.Workspace.CodeRuns != 1 {
			t.Fatalf("code runs = %d, want 1", stats.Workspace.CodeRuns)
		}
	})

	t.Run("fellows and other organizations cannot see analytics", func(t *testing.T) {
		if rec := get(asUser(fellowUser)); rec.Code != http.StatusForbidden {
			t.Fatalf("fellow: got %d", rec.Code)
		}
		if rec := get(asUser(outsider)); rec.Code != http.StatusForbidden {
			t.Fatalf("other organization: got %d", rec.Code)
		}
	})
}
