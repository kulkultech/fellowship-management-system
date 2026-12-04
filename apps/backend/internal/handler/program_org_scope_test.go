package handler_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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

// progScopeEnv is two companies (A and B), each with one program, a fellow, a session and an
// assignment, plus a mentor assigned to A's program, all behind the real route patterns.
type progScopeEnv struct {
	router *chi.Mux

	orgA, orgB         uuid.UUID
	programA, programB *model.Program
	fellowA, fellowB   *model.Applicant
	sessA, sessB       *model.ProgramSession
	asgA, asgB         *model.ProgramAssignment
	subA, subB         *model.AssignmentSubmission

	mentorA                 *model.User // assigned mentor of programA
	adminAUser, adminBUser  *model.User
	adminA, adminB          *auth.Claims
	reviewerB, superadmin   *auth.Claims
	mentorAClaims, stranger *auth.Claims
	fellowAClaims           *auth.Claims
}

func progScopeSetup(t *testing.T) *progScopeEnv {
	t.Helper()
	ctx := context.Background()
	userRepo := repository.NewUserRepository(nil)
	programRepo := repository.NewProgramRepository(nil)
	applicantRepo := repository.NewApplicantRepository(nil)
	mentorRepo := repository.NewMentorRepository(nil)
	sessionRepo := repository.NewSessionRepository(nil, applicantRepo)
	assignmentRepo := repository.NewAssignmentRepository(nil, applicantRepo, userRepo)
	credentialRepo := repository.NewCredentialRepository(nil)
	orgRepo := repository.NewOrgRepository(nil)
	trackRepo := repository.NewTrackRepository(nil)

	e := &progScopeEnv{orgA: uuid.New(), orgB: uuid.New()}
	var err error
	if e.programA, err = programRepo.Create(ctx, &model.Program{ID: uuid.New(), OrganizationID: e.orgA, Slug: "prog-a", Name: "Program A"}); err != nil {
		t.Fatal(err)
	}
	if e.programB, err = programRepo.Create(ctx, &model.Program{ID: uuid.New(), OrganizationID: e.orgB, Slug: "prog-b", Name: "Program B"}); err != nil {
		t.Fatal(err)
	}

	newFellow := func(org uuid.UUID, program uuid.UUID, email string) *model.Applicant {
		a, _, err := applicantRepo.CreateOrGet(ctx, &model.Applicant{
			ID: uuid.New(), OrganizationID: org, ProgramID: program, Email: email,
			FullName: email, CurrentStage: model.StageApprovedForLive,
		})
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	e.fellowA = newFellow(e.orgA, e.programA.ID, "fellow-a@scope.test")
	e.fellowB = newFellow(e.orgB, e.programB.ID, "fellow-b@scope.test")

	if e.mentorA, err = userRepo.Create(ctx, "mentor-a@scope.test", "hash", "Mentor A", model.RoleMentor, &e.orgA); err != nil {
		t.Fatal(err)
	}
	if _, err = mentorRepo.AssignMentor(ctx, e.programA.ID, e.mentorA.ID, "Mentor", ""); err != nil {
		t.Fatal(err)
	}
	if e.adminAUser, err = userRepo.Create(ctx, "admin-a@scope.test", "hash", "Admin A", model.RoleOrgAdmin, &e.orgA); err != nil {
		t.Fatal(err)
	}
	if e.adminBUser, err = userRepo.Create(ctx, "admin-b@scope.test", "hash", "Admin B", model.RoleOrgAdmin, &e.orgB); err != nil {
		t.Fatal(err)
	}

	start := time.Date(2030, 3, 5, 9, 0, 0, 0, time.UTC)
	newSession := func(program uuid.UUID) *model.ProgramSession {
		s, err := sessionRepo.CreateSession(ctx, &model.ProgramSession{
			ID: uuid.New(), ProgramID: program, Title: "Session", SessionType: model.SessionTypeLiveLecture,
			StartTime: start, EndTime: start.Add(time.Hour), TargetApplicantIDs: []uuid.UUID{},
		})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	e.sessA = newSession(e.programA.ID)
	e.sessB = newSession(e.programB.ID)

	newAssignment := func(program uuid.UUID, fellow *model.Applicant) (*model.ProgramAssignment, *model.AssignmentSubmission) {
		a, err := assignmentRepo.CreateAssignment(ctx, &model.ProgramAssignment{
			ProgramID: program, Title: "Homework", MaxScore: 100, Status: model.AssignmentStatusPublished,
		})
		if err != nil {
			t.Fatal(err)
		}
		sub, err := assignmentRepo.SubmitAssignment(ctx, &model.AssignmentSubmission{
			ID: uuid.New(), AssignmentID: a.ID, ApplicantID: fellow.ID, Notes: "done",
			Status: model.AssignmentSubmissionSubmitted,
		})
		if err != nil {
			t.Fatal(err)
		}
		return a, sub
	}
	e.asgA, e.subA = newAssignment(e.programA.ID, e.fellowA)
	e.asgB, e.subB = newAssignment(e.programB.ID, e.fellowB)

	e.adminA = &auth.Claims{UserID: e.adminAUser.ID, Email: e.adminAUser.Email, Role: model.RoleOrgAdmin, OrganizationID: &e.orgA}
	e.adminB = &auth.Claims{UserID: e.adminBUser.ID, Email: e.adminBUser.Email, Role: model.RoleOrgAdmin, OrganizationID: &e.orgB}
	e.reviewerB = &auth.Claims{UserID: uuid.New(), Email: "reviewer-b@scope.test", Role: model.RoleReviewer, OrganizationID: &e.orgB}
	e.superadmin = &auth.Claims{UserID: uuid.New(), Email: "root@scope.test", Role: model.RoleSuperadmin}
	e.mentorAClaims = &auth.Claims{UserID: e.mentorA.ID, Email: e.mentorA.Email, Role: model.RoleMentor, OrganizationID: &e.orgA}
	e.stranger = &auth.Claims{UserID: uuid.New(), Email: "nobody@scope.test", Role: model.RoleCandidate}
	e.fellowAClaims = &auth.Claims{UserID: uuid.New(), Email: e.fellowA.Email, Role: model.RoleCandidate}

	sh := handler.NewSessionHandler(sessionRepo, programRepo, applicantRepo, mentorRepo, userRepo)
	ah := handler.NewAssignmentHandler(assignmentRepo, programRepo, applicantRepo, mentorRepo, userRepo)
	ch := handler.NewCredentialHandler(credentialRepo, applicantRepo, programRepo, orgRepo, trackRepo, userRepo, nil, "https://fellowhire.test")
	cand := handler.NewCandidateHandler(orgRepo, programRepo, trackRepo, applicantRepo,
		repository.NewSubmissionRepository(nil), repository.NewAIInterviewRepository(nil))
	mh := handler.NewMentorHandler(mentorRepo, userRepo, programRepo, applicantRepo)

	r := chi.NewRouter()
	r.Route("/programs/{programId}/sessions", func(s chi.Router) {
		s.Get("/", sh.ListSessions)
		s.Post("/", sh.CreateSession)
		s.Get("/mentors", sh.ListSessionMentors)
		s.Get("/attendance-summary", sh.GetAttendanceSummary)
		s.Get("/{sessionId}", sh.GetSession)
		s.Put("/{sessionId}", sh.UpdateSession)
		s.Delete("/{sessionId}", sh.DeleteSession)
		s.Get("/{sessionId}/attendance", sh.GetSessionAttendance)
		s.Post("/{sessionId}/attendance", sh.BatchUpdateAttendance)
		s.Post("/{sessionId}/attendance/{applicantId}/validate", sh.ValidateAttendance)
	})
	r.Get("/programs/{programId}/attendance-summary", sh.GetAttendanceSummary)
	r.Get("/sessions/{sessionId}", sh.GetSession)
	r.Route("/programs/{programId}/assignments", func(a chi.Router) {
		a.Get("/", ah.ListAssignments)
		a.Post("/", ah.CreateAssignment)
		a.Get("/{assignmentId}", ah.GetAssignment)
		a.Put("/{assignmentId}", ah.UpdateAssignment)
		a.Delete("/{assignmentId}", ah.DeleteAssignment)
		a.Get("/{assignmentId}/submissions", ah.ListSubmissions)
		a.Post("/{assignmentId}/submissions/{submissionId}/grade", ah.GradeSubmission)
	})
	r.Get("/programs/{programId}/certificates", ch.ListProgramCertificates)
	r.Get("/applicants/{applicantId}/credentials", ch.GetApplicantCredentials)
	r.Post("/applicants/{applicantId}/certificate", ch.GenerateOrUpdateCertificate)
	r.Post("/certificates/{certificateId}/send-email", ch.SendCertificateEmail)
	r.Get("/candidate/applications", cand.GetCandidateApplications)
	r.Delete("/candidate/applications/{id}", cand.DeleteCandidateApplication)
	r.Get("/mentor/programs/{id}/fellows", mh.ListFellows)
	e.router = r
	return e
}

// progScopeDo sends a request as the given user; body is JSON-encoded when not nil.
func (e *progScopeEnv) progScopeDo(t *testing.T, method, url string, claims *auth.Claims, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, url, &buf)
	req.Header.Set("Content-Type", "application/json")
	if claims != nil {
		req = req.WithContext(middleware.WithUser(req.Context(), claims))
	}
	rec := httptest.NewRecorder()
	e.router.ServeHTTP(rec, req)
	return rec
}

func progScopeExpect(t *testing.T, rec *httptest.ResponseRecorder, want int, what string) {
	t.Helper()
	if rec.Code != want {
		t.Errorf("%s: status %d, want %d (body %s)", what, rec.Code, want, rec.Body.String())
	}
}

func progScopeSessionCount(t *testing.T, rec *httptest.ResponseRecorder) int {
	t.Helper()
	var body struct {
		Sessions []json.RawMessage `json:"sessions"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode sessions: %v (%s)", err, rec.Body.String())
	}
	return len(body.Sessions)
}

func progScopeSessionBody(mentorID *uuid.UUID) map[string]any {
	start := time.Date(2030, 3, 6, 9, 0, 0, 0, time.UTC)
	b := map[string]any{
		"title": "Workshop", "session_type": "live_lecture",
		"start_time": start.Format(time.RFC3339), "end_time": start.Add(time.Hour).Format(time.RFC3339),
		"meeting_url": "https://meet.example.test/x", "auto_generate_meeting": false,
		"sync_indonesian_calendar": false, "send_calendar_invites": false,
	}
	if mentorID != nil {
		b["mentor_id"] = mentorID.String()
	}
	return b
}

func TestProgScope_SessionsRefuseOtherCompany(t *testing.T) {
	e := progScopeSetup(t)
	base := "/programs/" + e.programA.ID.String() + "/sessions"
	sess := base + "/" + e.sessA.ID.String()
	update := map[string]any{"title": "Hijacked", "start_time": e.sessA.StartTime.Format(time.RFC3339), "end_time": e.sessA.EndTime.Format(time.RFC3339), "sync_indonesian_calendar": false}
	attendance := map[string]any{"attendances": []map[string]any{{"applicant_id": e.fellowA.ID.String(), "status": "present"}}}

	for _, c := range []*auth.Claims{e.adminB, e.reviewerB} {
		if rec := e.progScopeDo(t, http.MethodGet, base, c, nil); rec.Code != http.StatusOK || progScopeSessionCount(t, rec) != 0 {
			t.Errorf("%s of B lists A's sessions: status %d, body %s", c.Role, rec.Code, rec.Body.String())
		}
		progScopeExpect(t, e.progScopeDo(t, http.MethodPost, base, c, progScopeSessionBody(nil)), http.StatusForbidden, c.Role+" create")
		progScopeExpect(t, e.progScopeDo(t, http.MethodPut, sess, c, update), http.StatusForbidden, c.Role+" update")
		progScopeExpect(t, e.progScopeDo(t, http.MethodDelete, sess, c, nil), http.StatusForbidden, c.Role+" delete")
		progScopeExpect(t, e.progScopeDo(t, http.MethodGet, sess, c, nil), http.StatusNotFound, c.Role+" get (program URL)")
		progScopeExpect(t, e.progScopeDo(t, http.MethodGet, "/sessions/"+e.sessA.ID.String(), c, nil), http.StatusNotFound, c.Role+" get (session URL)")
		progScopeExpect(t, e.progScopeDo(t, http.MethodGet, sess+"/attendance", c, nil), http.StatusForbidden, c.Role+" attendance list")
		progScopeExpect(t, e.progScopeDo(t, http.MethodPost, sess+"/attendance", c, attendance), http.StatusForbidden, c.Role+" attendance batch")
		progScopeExpect(t, e.progScopeDo(t, http.MethodPost, sess+"/attendance/"+e.fellowA.ID.String()+"/validate", c, map[string]any{"status": "present"}), http.StatusForbidden, c.Role+" attendance validate")
		progScopeExpect(t, e.progScopeDo(t, http.MethodGet, base+"/mentors", c, nil), http.StatusForbidden, c.Role+" mentors")
		progScopeExpect(t, e.progScopeDo(t, http.MethodGet, base+"/attendance-summary", c, nil), http.StatusForbidden, c.Role+" attendance summary")
		progScopeExpect(t, e.progScopeDo(t, http.MethodGet, "/programs/"+e.programA.ID.String()+"/attendance-summary", c, nil), http.StatusForbidden, c.Role+" program attendance summary")
	}

	// A candidate who isn't in the program sees nothing either
	if rec := e.progScopeDo(t, http.MethodGet, base, e.stranger, nil); progScopeSessionCount(t, rec) != 0 {
		t.Errorf("stranger lists sessions: %s", rec.Body.String())
	}
	progScopeExpect(t, e.progScopeDo(t, http.MethodGet, "/sessions/"+e.sessA.ID.String(), e.stranger, nil), http.StatusNotFound, "stranger get session")
}

func TestProgScope_SessionsAllowOwnCompanyAndSuperadmin(t *testing.T) {
	e := progScopeSetup(t)
	base := "/programs/" + e.programA.ID.String() + "/sessions"
	sess := base + "/" + e.sessA.ID.String()

	for _, c := range []*auth.Claims{e.adminA, e.superadmin} {
		if rec := e.progScopeDo(t, http.MethodGet, base, c, nil); rec.Code != http.StatusOK || progScopeSessionCount(t, rec) != 1 {
			t.Errorf("%s lists sessions: status %d, body %s", c.Role, rec.Code, rec.Body.String())
		}
		progScopeExpect(t, e.progScopeDo(t, http.MethodGet, sess, c, nil), http.StatusOK, c.Role+" get")
		progScopeExpect(t, e.progScopeDo(t, http.MethodGet, sess+"/attendance", c, nil), http.StatusOK, c.Role+" attendance list")
		progScopeExpect(t, e.progScopeDo(t, http.MethodGet, base+"/mentors", c, nil), http.StatusOK, c.Role+" mentors")
		progScopeExpect(t, e.progScopeDo(t, http.MethodGet, base+"/attendance-summary", c, nil), http.StatusOK, c.Role+" attendance summary")
		update := map[string]any{"title": "Renamed by " + c.Role, "start_time": e.sessA.StartTime.Format(time.RFC3339), "end_time": e.sessA.EndTime.Format(time.RFC3339), "sync_indonesian_calendar": false}
		progScopeExpect(t, e.progScopeDo(t, http.MethodPut, sess, c, update), http.StatusOK, c.Role+" update")
	}

	// Attendance only for the program's own fellows
	ok := map[string]any{"attendances": []map[string]any{{"applicant_id": e.fellowA.ID.String(), "status": "present"}}}
	progScopeExpect(t, e.progScopeDo(t, http.MethodPost, sess+"/attendance", e.adminA, ok), http.StatusOK, "batch own fellow")
	foreign := map[string]any{"attendances": []map[string]any{{"applicant_id": e.fellowB.ID.String(), "status": "present"}}}
	progScopeExpect(t, e.progScopeDo(t, http.MethodPost, sess+"/attendance", e.adminA, foreign), http.StatusBadRequest, "batch other company's fellow")
	progScopeExpect(t, e.progScopeDo(t, http.MethodPost, sess+"/attendance/"+e.fellowB.ID.String()+"/validate", e.adminA, map[string]any{"status": "present"}), http.StatusNotFound, "validate other company's fellow")

	// A session's mentor must belong to the program
	progScopeExpect(t, e.progScopeDo(t, http.MethodPost, base, e.adminA, progScopeSessionBody(&e.mentorA.ID)), http.StatusCreated, "create with program mentor")
	progScopeExpect(t, e.progScopeDo(t, http.MethodPost, base, e.adminA, progScopeSessionBody(&e.adminAUser.ID)), http.StatusCreated, "create with own-company admin as mentor")
	progScopeExpect(t, e.progScopeDo(t, http.MethodPost, base, e.adminA, progScopeSessionBody(&e.adminBUser.ID)), http.StatusBadRequest, "create with other company's admin as mentor")
	stray := uuid.New()
	progScopeExpect(t, e.progScopeDo(t, http.MethodPost, base, e.adminA, progScopeSessionBody(&stray)), http.StatusBadRequest, "create with unknown mentor")

	progScopeExpect(t, e.progScopeDo(t, http.MethodDelete, sess, e.superadmin, nil), http.StatusOK, "superadmin delete")
}

func TestProgScope_MentorCannotReachOtherProgramsSessionThroughOwnURL(t *testing.T) {
	e := progScopeSetup(t)
	viaA := "/programs/" + e.programA.ID.String() + "/sessions/" + e.sessB.ID.String()
	update := map[string]any{"title": "Hijacked", "start_time": e.sessB.StartTime.Format(time.RFC3339), "end_time": e.sessB.EndTime.Format(time.RFC3339), "sync_indonesian_calendar": false}

	progScopeExpect(t, e.progScopeDo(t, http.MethodPut, viaA, e.mentorAClaims, update), http.StatusNotFound, "update B's session via A")
	progScopeExpect(t, e.progScopeDo(t, http.MethodDelete, viaA, e.mentorAClaims, nil), http.StatusNotFound, "delete B's session via A")
	progScopeExpect(t, e.progScopeDo(t, http.MethodGet, viaA, e.mentorAClaims, nil), http.StatusNotFound, "get B's session via A")
	progScopeExpect(t, e.progScopeDo(t, http.MethodGet, viaA+"/attendance", e.mentorAClaims, nil), http.StatusNotFound, "attendance of B's session via A")
	progScopeExpect(t, e.progScopeDo(t, http.MethodPost, viaA+"/attendance", e.mentorAClaims, map[string]any{"attendances": []any{}}), http.StatusNotFound, "batch attendance of B's session via A")
	progScopeExpect(t, e.progScopeDo(t, http.MethodPost, viaA+"/attendance/"+e.fellowB.ID.String()+"/validate", e.mentorAClaims, nil), http.StatusNotFound, "validate in B's session via A")
	// Superadmins too: the session must belong to the program in the URL
	progScopeExpect(t, e.progScopeDo(t, http.MethodPut, viaA, e.superadmin, update), http.StatusNotFound, "superadmin update via wrong program")

	// Their own program's session still works
	own := "/programs/" + e.programA.ID.String() + "/sessions/" + e.sessA.ID.String()
	ownUpdate := map[string]any{"title": "Renamed", "start_time": e.sessA.StartTime.Format(time.RFC3339), "end_time": e.sessA.EndTime.Format(time.RFC3339), "sync_indonesian_calendar": false}
	progScopeExpect(t, e.progScopeDo(t, http.MethodPut, own, e.mentorAClaims, ownUpdate), http.StatusOK, "mentor updates own program's session")
}

func TestProgScope_FellowStillSeesSessions(t *testing.T) {
	e := progScopeSetup(t)
	base := "/programs/" + e.programA.ID.String() + "/sessions"
	rec := e.progScopeDo(t, http.MethodGet, base, e.fellowAClaims, nil)
	if rec.Code != http.StatusOK || progScopeSessionCount(t, rec) != 1 {
		t.Errorf("fellow lists sessions: status %d, body %s", rec.Code, rec.Body.String())
	}
	progScopeExpect(t, e.progScopeDo(t, http.MethodGet, "/sessions/"+e.sessA.ID.String(), e.fellowAClaims, nil), http.StatusOK, "fellow gets own program's session")
	progScopeExpect(t, e.progScopeDo(t, http.MethodGet, base+"/"+e.sessA.ID.String(), e.fellowAClaims, nil), http.StatusOK, "fellow gets session via program URL")
	progScopeExpect(t, e.progScopeDo(t, http.MethodGet, "/sessions/"+e.sessB.ID.String(), e.fellowAClaims, nil), http.StatusNotFound, "fellow gets another program's session")
}

func TestProgScope_Assignments(t *testing.T) {
	e := progScopeSetup(t)
	base := "/programs/" + e.programA.ID.String() + "/assignments"
	asg := base + "/" + e.asgA.ID.String()
	create := map[string]any{"title": "New", "status": "published", "max_score": 10, "notify_fellows": false}
	update := map[string]any{"title": "Changed", "notify_fellows": false}
	grade := map[string]any{"score": 90, "feedback": "ok"}

	for _, c := range []*auth.Claims{e.adminB, e.reviewerB} {
		progScopeExpect(t, e.progScopeDo(t, http.MethodPost, base, c, create), http.StatusForbidden, c.Role+" create")
		progScopeExpect(t, e.progScopeDo(t, http.MethodPut, asg, c, update), http.StatusForbidden, c.Role+" update")
		progScopeExpect(t, e.progScopeDo(t, http.MethodDelete, asg, c, nil), http.StatusForbidden, c.Role+" delete")
		progScopeExpect(t, e.progScopeDo(t, http.MethodGet, asg+"/submissions", c, nil), http.StatusForbidden, c.Role+" submissions")
		progScopeExpect(t, e.progScopeDo(t, http.MethodPost, asg+"/submissions/"+e.subA.ID.String()+"/grade", c, grade), http.StatusForbidden, c.Role+" grade")
		progScopeExpect(t, e.progScopeDo(t, http.MethodGet, asg, c, nil), http.StatusNotFound, c.Role+" get")
		var list struct {
			Count int `json:"count"`
		}
		rec := e.progScopeDo(t, http.MethodGet, base, c, nil)
		_ = json.Unmarshal(rec.Body.Bytes(), &list)
		if rec.Code != http.StatusOK || list.Count != 0 {
			t.Errorf("%s of B lists A's assignments: status %d, body %s", c.Role, rec.Code, rec.Body.String())
		}
	}

	// A published assignment is for the program's staff and fellows only
	progScopeExpect(t, e.progScopeDo(t, http.MethodGet, asg, e.stranger, nil), http.StatusNotFound, "stranger gets published assignment")
	progScopeExpect(t, e.progScopeDo(t, http.MethodGet, asg, e.fellowAClaims, nil), http.StatusOK, "fellow gets published assignment")
	progScopeExpect(t, e.progScopeDo(t, http.MethodGet, base+"/"+e.asgB.ID.String(), e.superadmin, nil), http.StatusNotFound, "assignment of another program via A's URL")

	// Mentor of A can't reach B's assignment or submission through A's URL
	viaA := base + "/" + e.asgB.ID.String()
	progScopeExpect(t, e.progScopeDo(t, http.MethodPut, viaA, e.mentorAClaims, update), http.StatusNotFound, "mentor updates B's assignment via A")
	progScopeExpect(t, e.progScopeDo(t, http.MethodDelete, viaA, e.mentorAClaims, nil), http.StatusNotFound, "mentor deletes B's assignment via A")
	progScopeExpect(t, e.progScopeDo(t, http.MethodGet, viaA+"/submissions", e.mentorAClaims, nil), http.StatusNotFound, "mentor lists B's submissions via A")
	progScopeExpect(t, e.progScopeDo(t, http.MethodPost, viaA+"/submissions/"+e.subB.ID.String()+"/grade", e.mentorAClaims, grade), http.StatusNotFound, "mentor grades B's submission via A")
	progScopeExpect(t, e.progScopeDo(t, http.MethodPost, asg+"/submissions/"+e.subB.ID.String()+"/grade", e.mentorAClaims, grade), http.StatusNotFound, "mentor grades B's submission under A's assignment")

	// Own company and superadmin still work
	progScopeExpect(t, e.progScopeDo(t, http.MethodPost, base, e.adminA, create), http.StatusCreated, "admin A create")
	progScopeExpect(t, e.progScopeDo(t, http.MethodPut, asg, e.adminA, update), http.StatusOK, "admin A update")
	progScopeExpect(t, e.progScopeDo(t, http.MethodGet, asg+"/submissions", e.adminA, nil), http.StatusOK, "admin A submissions")
	progScopeExpect(t, e.progScopeDo(t, http.MethodPost, asg+"/submissions/"+e.subA.ID.String()+"/grade", e.mentorAClaims, grade), http.StatusOK, "mentor A grade")
	progScopeExpect(t, e.progScopeDo(t, http.MethodPost, asg+"/submissions/"+e.subA.ID.String()+"/grade", e.superadmin, grade), http.StatusOK, "superadmin grade")
	progScopeExpect(t, e.progScopeDo(t, http.MethodDelete, asg, e.superadmin, nil), http.StatusOK, "superadmin delete")
}

func TestProgScope_Certificates(t *testing.T) {
	e := progScopeSetup(t)
	generate := "/applicants/" + e.fellowA.ID.String() + "/certificate"
	list := "/programs/" + e.programA.ID.String() + "/certificates"
	creds := "/applicants/" + e.fellowA.ID.String() + "/credentials"
	body := map[string]any{"send_email": false}

	for _, c := range []*auth.Claims{e.stranger, e.fellowAClaims, e.adminB, e.reviewerB, e.mentorAClaims} {
		progScopeExpect(t, e.progScopeDo(t, http.MethodPost, generate, c, body), http.StatusNotFound, c.Email+" generates certificate")
		progScopeExpect(t, e.progScopeDo(t, http.MethodGet, list, c, nil), http.StatusNotFound, c.Email+" lists certificates")
		progScopeExpect(t, e.progScopeDo(t, http.MethodGet, creds, c, nil), http.StatusNotFound, c.Email+" reads applicant credentials")
	}

	rec := e.progScopeDo(t, http.MethodPost, generate, e.adminA, body)
	progScopeExpect(t, rec, http.StatusOK, "admin A generates certificate")
	var cert struct {
		ID uuid.UUID `json:"id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &cert)
	progScopeExpect(t, e.progScopeDo(t, http.MethodPost, generate, e.superadmin, body), http.StatusOK, "superadmin generates certificate")
	progScopeExpect(t, e.progScopeDo(t, http.MethodGet, list, e.adminA, nil), http.StatusOK, "admin A lists certificates")
	progScopeExpect(t, e.progScopeDo(t, http.MethodGet, creds, e.adminA, nil), http.StatusOK, "admin A reads credentials")

	sendEmail := "/certificates/" + cert.ID.String() + "/send-email"
	for _, c := range []*auth.Claims{e.stranger, e.fellowAClaims, e.adminB} {
		progScopeExpect(t, e.progScopeDo(t, http.MethodPost, sendEmail, c, nil), http.StatusNotFound, c.Email+" emails certificate")
	}
}

func TestProgScope_CandidateApplicationsAndMentorFellows(t *testing.T) {
	e := progScopeSetup(t)
	lookup := "/candidate/applications?email=" + e.fellowA.Email
	count := func(rec *httptest.ResponseRecorder) int {
		var body struct {
			Applications []json.RawMessage `json:"applications"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		return len(body.Applications)
	}
	if n := count(e.progScopeDo(t, http.MethodGet, lookup, e.adminB, nil)); n != 0 {
		t.Errorf("admin B sees %d of company A's applications, want 0", n)
	}
	if n := count(e.progScopeDo(t, http.MethodGet, lookup, e.adminA, nil)); n != 1 {
		t.Errorf("admin A sees %d applications, want 1", n)
	}
	if n := count(e.progScopeDo(t, http.MethodGet, lookup, e.superadmin, nil)); n != 1 {
		t.Errorf("superadmin sees %d applications, want 1", n)
	}
	if n := count(e.progScopeDo(t, http.MethodGet, "/candidate/applications", e.fellowAClaims, nil)); n != 1 {
		t.Errorf("fellow sees %d of their own applications, want 1", n)
	}

	fellows := "/mentor/programs/" + e.programA.ID.String() + "/fellows"
	progScopeExpect(t, e.progScopeDo(t, http.MethodGet, fellows, e.adminB, nil), http.StatusNotFound, "admin B lists A's fellows")
	progScopeExpect(t, e.progScopeDo(t, http.MethodGet, fellows, e.adminA, nil), http.StatusOK, "admin A lists fellows")
	progScopeExpect(t, e.progScopeDo(t, http.MethodGet, fellows, e.mentorAClaims, nil), http.StatusOK, "mentor A lists fellows")

	del := "/candidate/applications/" + e.fellowA.ID.String()
	progScopeExpect(t, e.progScopeDo(t, http.MethodDelete, del, e.adminB, nil), http.StatusForbidden, "admin B deletes A's applicant")
	progScopeExpect(t, e.progScopeDo(t, http.MethodDelete, del, e.adminA, nil), http.StatusOK, "admin A deletes own applicant")
}
