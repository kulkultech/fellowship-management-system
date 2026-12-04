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

// adminScopeEnv holds two companies, A and B, with data that belongs to A.
type adminScopeEnv struct {
	h          *handler.AdminHandler
	orgA, orgB uuid.UUID
	programA   *model.Program
	trackA     *model.Track
	setA       *model.QuestionSet // organization A's set
	setProgA   *model.QuestionSet // no organization, tied to program A
	setOrphan  *model.QuestionSet // neither organization nor program
	setB       *model.QuestionSet
	applicantA *model.Applicant
	userA      *model.User // a member of A
	userB      *model.User // a member of B

	adminA, reviewerA, adminB, superadmin, noOrgAdmin, staleOrgAdmin, primaryOrgAdmin *auth.Claims
}

func adminScopeSetup(t *testing.T) *adminScopeEnv {
	t.Helper()
	ctx := context.Background()
	orgRepo := repository.NewOrgRepository(nil)
	progRepo := repository.NewProgramRepository(nil)
	appRepo := repository.NewApplicantRepository(nil)
	trackRepo := repository.NewTrackRepository(nil)
	qsetRepo := repository.NewQuestionSetRepository(nil)
	userRepo := repository.NewUserRepository(nil)

	h := handler.NewAdminHandler(appRepo, repository.NewSubmissionRepository(nil), repository.NewMCQRepository(nil), qsetRepo,
		trackRepo, repository.NewAIInterviewRepository(nil), progRepo, orgRepo, userRepo, nil, "https://example.test")
	h.SetMentorRepo(repository.NewMentorRepository(nil))

	orgA, err := orgRepo.Register(ctx, "scope-a", "Scope A", "a@scope-a.test", "", model.OrgStatusApproved)
	if err != nil {
		t.Fatal(err)
	}
	orgB, err := orgRepo.Register(ctx, "scope-b", "Scope B", "b@scope-b.test", "", model.OrgStatusApproved)
	if err != nil {
		t.Fatal(err)
	}
	programA, err := progRepo.Create(ctx, &model.Program{ID: uuid.New(), OrganizationID: orgA.ID, Slug: "scope-a-prog", Name: "Scope A Program",
		Status: "published", OpenDate: time.Now().Add(-time.Hour), EndDate: time.Now().Add(24 * time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	trackA, err := trackRepo.Create(ctx, &model.Track{ID: uuid.New(), ProgramID: programA.ID, Slug: "scope-a-track", Name: "Scope A Track"})
	if err != nil {
		t.Fatal(err)
	}
	newSet := func(name string, org, prog *uuid.UUID) *model.QuestionSet {
		s, err := qsetRepo.Create(ctx, &model.QuestionSet{ID: uuid.New(), OrganizationID: org, ProgramID: prog, Name: name,
			Category: "Logic", DurationMinutes: 30, PassingScore: 70})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	applicantA, _, err := appRepo.CreateOrGet(ctx, &model.Applicant{OrganizationID: orgA.ID, ProgramID: programA.ID,
		Email: "fellow@scope-a.test", FullName: "Fellow A", CurrentStage: model.StageApprovedForLive})
	if err != nil {
		t.Fatal(err)
	}
	userA, _ := userRepo.Create(ctx, "mentor@scope-a.test", "", "Mentor A", model.RoleMentor, &orgA.ID)
	userB, _ := userRepo.Create(ctx, "mentor@scope-b.test", "", "Mentor B", model.RoleMentor, &orgB.ID)

	staff := func(role string, org *uuid.UUID) *auth.Claims {
		return &auth.Claims{UserID: uuid.New(), Email: role + "@claims.test", Role: role, OrganizationID: org}
	}
	stale := uuid.New()
	primary := uuid.MustParse("00000000-0000-0000-0000-000000000001")
	return &adminScopeEnv{
		h: h, orgA: orgA.ID, orgB: orgB.ID, programA: programA, trackA: trackA,
		setA:       newSet("A set", &orgA.ID, nil),
		setProgA:   newSet("Program A set", nil, &programA.ID),
		setOrphan:  newSet("Orphan set", nil, nil),
		setB:       newSet("B set", &orgB.ID, nil),
		applicantA: applicantA, userA: userA, userB: userB,
		adminA:          staff(model.RoleOrgAdmin, &orgA.ID),
		reviewerA:       staff(model.RoleReviewer, &orgA.ID),
		adminB:          staff(model.RoleOrgAdmin, &orgB.ID),
		superadmin:      staff(model.RoleSuperadmin, nil),
		noOrgAdmin:      staff(model.RoleOrgAdmin, nil),
		staleOrgAdmin:   staff(model.RoleOrgAdmin, &stale),
		primaryOrgAdmin: staff(model.RoleOrgAdmin, &primary),
	}
}

// adminScopeDo calls an admin handler as the given user, with chi URL params and a JSON body.
func adminScopeDo(fn http.HandlerFunc, method, target string, params map[string]string, body any, claims *auth.Claims) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, target, &buf)
	req.Header.Set("Content-Type", "application/json")
	rctx := chi.NewRouteContext()
	for k, v := range params {
		rctx.URLParams.Add(k, v)
	}
	ctx := context.WithValue(req.Context(), chi.RouteCtxKey, rctx)
	if claims != nil {
		ctx = middleware.WithUser(ctx, claims)
	}
	rec := httptest.NewRecorder()
	fn(rec, req.WithContext(ctx))
	return rec
}

func TestAdminOrgScope(t *testing.T) {
	type call struct {
		fn     func(e *adminScopeEnv) http.HandlerFunc
		method string
		target func(e *adminScopeEnv) string
		params func(e *adminScopeEnv) map[string]string
		body   func(e *adminScopeEnv) any
	}
	prog := func(e *adminScopeEnv) map[string]string { return map[string]string{"id": e.programA.ID.String()} }
	track := func(e *adminScopeEnv) map[string]string { return map[string]string{"id": e.trackA.ID.String()} }
	app := func(e *adminScopeEnv) map[string]string { return map[string]string{"id": e.applicantA.ID.String()} }
	set := func(pick func(e *adminScopeEnv) *model.QuestionSet) func(e *adminScopeEnv) map[string]string {
		return func(e *adminScopeEnv) map[string]string { return map[string]string{"id": pick(e).ID.String()} }
	}
	setA := func(e *adminScopeEnv) *model.QuestionSet { return e.setA }
	setProgA := func(e *adminScopeEnv) *model.QuestionSet { return e.setProgA }
	setOrphan := func(e *adminScopeEnv) *model.QuestionSet { return e.setOrphan }
	path := func(p string) func(*adminScopeEnv) string { return func(*adminScopeEnv) string { return p } }
	noBody := func(*adminScopeEnv) any { return nil }
	fixed := func(v any) func(*adminScopeEnv) any { return func(*adminScopeEnv) any { return v } }
	noParams := func(*adminScopeEnv) map[string]string { return nil }

	calls := map[string]call{
		"UpdateProgramDetails": {func(e *adminScopeEnv) http.HandlerFunc { return e.h.UpdateProgramDetails }, http.MethodPut, path("/admin/programs/x"), prog, fixed(map[string]any{"name": "Renamed"})},
		"UpdatePipelineConfig": {func(e *adminScopeEnv) http.HandlerFunc { return e.h.UpdatePipelineConfig }, http.MethodPut, path("/admin/programs/x/pipeline-config"), prog, fixed(map[string]any{"enable_mcq": true})},
		"UpdateCandidateFlow":  {func(e *adminScopeEnv) http.HandlerFunc { return e.h.UpdateCandidateFlow }, http.MethodPut, path("/admin/programs/x/candidate-flow"), prog, fixed(map[string]any{"flow": []string{"fill_form"}})},
		"UpdateProgramRubric":  {func(e *adminScopeEnv) http.HandlerFunc { return e.h.UpdateProgramRubric }, http.MethodPut, path("/admin/programs/x/rubric"), prog, fixed(map[string]any{})},
		"GetEmailTemplates":    {func(e *adminScopeEnv) http.HandlerFunc { return e.h.GetProgramEmailTemplates }, http.MethodGet, path("/admin/programs/x/email-templates"), prog, noBody},
		"ListProgramQuestions": {func(e *adminScopeEnv) http.HandlerFunc { return e.h.ListProgramQuestions }, http.MethodGet, path("/admin/programs/x/questions"), prog, noBody},
		"ListProgramMentors":   {func(e *adminScopeEnv) http.HandlerFunc { return e.h.ListProgramMentors }, http.MethodGet, path("/admin/programs/x/mentors"), prog, noBody},
		"ListProgramTracks":    {func(e *adminScopeEnv) http.HandlerFunc { return e.h.ListProgramTracks }, http.MethodGet, path("/admin/programs/x/tracks"), prog, noBody},
		"DeleteProgram":        {func(e *adminScopeEnv) http.HandlerFunc { return e.h.DeleteProgram }, http.MethodDelete, path("/admin/programs/x"), prog, noBody},
		"AssignMentorA": {func(e *adminScopeEnv) http.HandlerFunc { return e.h.AssignProgramMentor }, http.MethodPost, path("/admin/programs/x/mentors"), prog,
			func(e *adminScopeEnv) any { return map[string]string{"user_id": e.userA.ID.String()} }},
		"AssignMentorB": {func(e *adminScopeEnv) http.HandlerFunc { return e.h.AssignProgramMentor }, http.MethodPost, path("/admin/programs/x/mentors"), prog,
			func(e *adminScopeEnv) any { return map[string]string{"user_id": e.userB.ID.String()} }},
		"RemoveMentor": {func(e *adminScopeEnv) http.HandlerFunc { return e.h.RemoveProgramMentor }, http.MethodDelete, path("/admin/programs/x/mentors/y"),
			func(e *adminScopeEnv) map[string]string {
				return map[string]string{"id": e.programA.ID.String(), "userId": e.userA.ID.String()}
			}, noBody},
		"CreateTrackWithSetB": {func(e *adminScopeEnv) http.HandlerFunc { return e.h.CreateProgramTrack }, http.MethodPost, path("/admin/programs/x/tracks"), prog,
			func(e *adminScopeEnv) any {
				return map[string]any{"slug": "t2", "name": "T2", "question_set_id": e.setB.ID.String()}
			}},
		"CreateTrackWithSetA": {func(e *adminScopeEnv) http.HandlerFunc { return e.h.CreateProgramTrack }, http.MethodPost, path("/admin/programs/x/tracks"), prog,
			func(e *adminScopeEnv) any {
				return map[string]any{"slug": "t2", "name": "T2", "question_set_id": e.setA.ID.String()}
			}},
		"LinkSetBToProgram": {func(e *adminScopeEnv) http.HandlerFunc { return e.h.UpdateProgramDetails }, http.MethodPut, path("/admin/programs/x"), prog,
			func(e *adminScopeEnv) any { return map[string]any{"name": "P", "question_set_id": e.setB.ID.String()} }},
		"CreateProgramWithSetA": {func(e *adminScopeEnv) http.HandlerFunc { return e.h.CreateProgram }, http.MethodPost, path("/admin/programs"), noParams,
			func(e *adminScopeEnv) any {
				return map[string]any{"slug": "new-prog", "name": "New", "question_set_id": e.setA.ID.String()}
			}},

		"UpdateTrack":        {func(e *adminScopeEnv) http.HandlerFunc { return e.h.UpdateTrack }, http.MethodPut, path("/admin/tracks/x"), track, fixed(map[string]any{"name": "T"})},
		"UpdateTrackRubric":  {func(e *adminScopeEnv) http.HandlerFunc { return e.h.UpdateTrackRubric }, http.MethodPut, path("/admin/tracks/x/rubric"), track, fixed(map[string]any{})},
		"DeleteTrack":        {func(e *adminScopeEnv) http.HandlerFunc { return e.h.DeleteTrack }, http.MethodDelete, path("/admin/tracks/x"), track, noBody},
		"ListTrackQuestions": {func(e *adminScopeEnv) http.HandlerFunc { return e.h.ListTrackQuestions }, http.MethodGet, path("/admin/tracks/x/questions"), track, noBody},
		"SaveTrackQuestions": {func(e *adminScopeEnv) http.HandlerFunc { return e.h.SaveTrackQuestions }, http.MethodPut, path("/admin/tracks/x/questions"), track, fixed(map[string]any{"questions": []any{}})},

		"GetSetA":         {func(e *adminScopeEnv) http.HandlerFunc { return e.h.GetQuestionSet }, http.MethodGet, path("/admin/question-sets/x"), set(setA), noBody},
		"UpdateSetA":      {func(e *adminScopeEnv) http.HandlerFunc { return e.h.UpdateQuestionSet }, http.MethodPut, path("/admin/question-sets/x"), set(setA), fixed(map[string]any{"name": "Q"})},
		"DeleteSetA":      {func(e *adminScopeEnv) http.HandlerFunc { return e.h.DeleteQuestionSet }, http.MethodDelete, path("/admin/question-sets/x"), set(setA), noBody},
		"DuplicateSetA":   {func(e *adminScopeEnv) http.HandlerFunc { return e.h.DuplicateQuestionSet }, http.MethodPost, path("/admin/question-sets/x/duplicate"), set(setA), noBody},
		"GetSetProgA":     {func(e *adminScopeEnv) http.HandlerFunc { return e.h.GetQuestionSet }, http.MethodGet, path("/admin/question-sets/x"), set(setProgA), noBody},
		"GetSetOrphan":    {func(e *adminScopeEnv) http.HandlerFunc { return e.h.GetQuestionSet }, http.MethodGet, path("/admin/question-sets/x"), set(setOrphan), noBody},
		"DeleteSetOrphan": {func(e *adminScopeEnv) http.HandlerFunc { return e.h.DeleteQuestionSet }, http.MethodDelete, path("/admin/question-sets/x"), set(setOrphan), noBody},

		"ListApplicantsA": {func(e *adminScopeEnv) http.HandlerFunc { return e.h.ListApplicants }, http.MethodGet,
			func(e *adminScopeEnv) string { return "/admin/applicants?program_id=" + e.programA.ID.String() }, noParams, noBody},
		"ApplicantDetail": {func(e *adminScopeEnv) http.HandlerFunc { return e.h.GetApplicantDetail }, http.MethodGet, path("/admin/applicants/x"), app, noBody},
		"ApplicantStage":  {func(e *adminScopeEnv) http.HandlerFunc { return e.h.UpdateApplicantStage }, http.MethodPost, path("/admin/applicants/x/stage"), app, fixed(map[string]any{"stage": model.StageRegistered})},
		"DeleteApplicant": {func(e *adminScopeEnv) http.HandlerFunc { return e.h.DeleteApplicant }, http.MethodDelete, path("/admin/applicants/x"), app, noBody},
		"InviteToRoom":    {func(e *adminScopeEnv) http.HandlerFunc { return e.h.InviteApplicantToProgramRoom }, http.MethodPost, path("/admin/applicants/x/invite-program-room"), app, noBody},

		"ListPrograms":     {func(e *adminScopeEnv) http.HandlerFunc { return e.h.ListPrograms }, http.MethodGet, path("/admin/programs"), noParams, noBody},
		"CreateProgram":    {func(e *adminScopeEnv) http.HandlerFunc { return e.h.CreateProgram }, http.MethodPost, path("/admin/programs"), noParams, fixed(map[string]any{"slug": "np", "name": "NP"})},
		"GetOrganization":  {func(e *adminScopeEnv) http.HandlerFunc { return e.h.GetCurrentOrganization }, http.MethodGet, path("/admin/organization"), noParams, noBody},
		"UpdateOrg":        {func(e *adminScopeEnv) http.HandlerFunc { return e.h.UpdateOrganization }, http.MethodPut, path("/admin/organization"), noParams, fixed(map[string]any{"name": "Renamed Org"})},
		"GetTeam":          {func(e *adminScopeEnv) http.HandlerFunc { return e.h.GetTeam }, http.MethodGet, path("/admin/team"), noParams, noBody},
		"ListQuestionSets": {func(e *adminScopeEnv) http.HandlerFunc { return e.h.ListQuestionSets }, http.MethodGet, path("/admin/question-sets"), noParams, noBody},
		"CreateSet":        {func(e *adminScopeEnv) http.HandlerFunc { return e.h.CreateQuestionSet }, http.MethodPost, path("/admin/question-sets"), noParams, fixed(map[string]any{"name": "S"})},
		"CreateSetInProgA": {func(e *adminScopeEnv) http.HandlerFunc { return e.h.CreateQuestionSet }, http.MethodPost, path("/admin/question-sets"), noParams,
			func(e *adminScopeEnv) any { return map[string]any{"name": "S", "program_id": e.programA.ID.String()} }},
	}

	who := map[string]func(e *adminScopeEnv) *auth.Claims{
		"adminA":          func(e *adminScopeEnv) *auth.Claims { return e.adminA },
		"reviewerA":       func(e *adminScopeEnv) *auth.Claims { return e.reviewerA },
		"adminB":          func(e *adminScopeEnv) *auth.Claims { return e.adminB },
		"superadmin":      func(e *adminScopeEnv) *auth.Claims { return e.superadmin },
		"noOrgAdmin":      func(e *adminScopeEnv) *auth.Claims { return e.noOrgAdmin },
		"staleOrgAdmin":   func(e *adminScopeEnv) *auth.Claims { return e.staleOrgAdmin },
		"primaryOrgAdmin": func(e *adminScopeEnv) *auth.Claims { return e.primaryOrgAdmin },
	}

	cases := []struct {
		call, caller string
		want         int
	}{
		// Program configuration: another company's admin sees "not found"; own admin and superadmin succeed
		{"UpdateProgramDetails", "adminB", http.StatusNotFound},
		{"UpdateProgramDetails", "adminA", http.StatusOK},
		{"UpdateProgramDetails", "superadmin", http.StatusOK},
		{"UpdatePipelineConfig", "adminB", http.StatusNotFound},
		{"UpdatePipelineConfig", "adminA", http.StatusOK},
		{"UpdateCandidateFlow", "adminB", http.StatusNotFound},
		{"UpdateCandidateFlow", "adminA", http.StatusOK},
		{"UpdateProgramRubric", "adminB", http.StatusNotFound},
		{"GetEmailTemplates", "adminB", http.StatusNotFound},
		{"GetEmailTemplates", "reviewerA", http.StatusOK},
		{"ListProgramQuestions", "adminB", http.StatusNotFound},
		{"ListProgramQuestions", "adminA", http.StatusOK},
		{"ListProgramTracks", "adminB", http.StatusNotFound},
		{"ListProgramMentors", "adminB", http.StatusNotFound},
		{"ListProgramMentors", "adminA", http.StatusOK},
		{"DeleteProgram", "adminB", http.StatusForbidden},
		{"DeleteProgram", "primaryOrgAdmin", http.StatusForbidden}, // the old "…0001" bypass
		{"DeleteProgram", "adminA", http.StatusOK},
		{"DeleteProgram", "superadmin", http.StatusOK},

		// Mentors: both the program and the person must be the caller's company's
		{"AssignMentorA", "adminB", http.StatusNotFound},
		{"AssignMentorB", "adminB", http.StatusNotFound},
		{"AssignMentorB", "adminA", http.StatusNotFound},
		{"AssignMentorA", "adminA", http.StatusOK},
		{"AssignMentorB", "superadmin", http.StatusOK},
		{"RemoveMentor", "adminB", http.StatusNotFound},
		{"RemoveMentor", "adminA", http.StatusOK},

		// Question sets picked for a program or track must be the program's company's
		{"CreateTrackWithSetB", "adminA", http.StatusNotFound},
		{"CreateTrackWithSetA", "adminA", http.StatusCreated},
		{"CreateTrackWithSetA", "adminB", http.StatusNotFound},
		{"CreateTrackWithSetB", "superadmin", http.StatusCreated},
		{"LinkSetBToProgram", "adminA", http.StatusNotFound},
		{"CreateProgramWithSetA", "adminB", http.StatusNotFound},
		{"CreateProgramWithSetA", "adminA", http.StatusCreated},

		// Tracks
		{"UpdateTrack", "adminB", http.StatusNotFound},
		{"UpdateTrack", "adminA", http.StatusOK},
		{"UpdateTrackRubric", "adminB", http.StatusNotFound},
		{"DeleteTrack", "adminB", http.StatusNotFound},
		{"DeleteTrack", "adminA", http.StatusOK},
		{"DeleteTrack", "superadmin", http.StatusOK},
		{"ListTrackQuestions", "adminB", http.StatusNotFound},
		{"ListTrackQuestions", "adminA", http.StatusOK},
		{"SaveTrackQuestions", "adminB", http.StatusNotFound},

		// Question sets
		{"GetSetA", "adminB", http.StatusNotFound},
		{"GetSetA", "adminA", http.StatusOK},
		{"GetSetA", "superadmin", http.StatusOK},
		{"UpdateSetA", "adminB", http.StatusNotFound},
		{"UpdateSetA", "adminA", http.StatusOK},
		{"DeleteSetA", "adminB", http.StatusNotFound},
		{"DeleteSetA", "adminA", http.StatusOK},
		{"DuplicateSetA", "adminB", http.StatusNotFound},
		{"DuplicateSetA", "adminA", http.StatusCreated},
		{"GetSetProgA", "adminB", http.StatusNotFound},
		{"GetSetProgA", "adminA", http.StatusOK},
		{"GetSetOrphan", "adminA", http.StatusNotFound},
		{"GetSetOrphan", "superadmin", http.StatusOK},
		{"DeleteSetOrphan", "adminA", http.StatusNotFound},
		{"DeleteSetOrphan", "superadmin", http.StatusOK},
		{"CreateSetInProgA", "adminB", http.StatusNotFound},
		{"CreateSetInProgA", "adminA", http.StatusCreated},

		// Applicants
		{"ListApplicantsA", "adminB", http.StatusNotFound},
		{"ListApplicantsA", "adminA", http.StatusOK},
		{"ListApplicantsA", "superadmin", http.StatusOK},
		{"ApplicantDetail", "adminB", http.StatusNotFound},
		{"ApplicantDetail", "adminA", http.StatusOK},
		{"ApplicantDetail", "reviewerA", http.StatusOK},
		{"ApplicantDetail", "superadmin", http.StatusOK},
		{"ApplicantStage", "adminB", http.StatusNotFound},
		{"ApplicantStage", "adminA", http.StatusOK},
		{"DeleteApplicant", "adminB", http.StatusForbidden},
		{"DeleteApplicant", "primaryOrgAdmin", http.StatusForbidden}, // the old "…0001" bypass
		{"DeleteApplicant", "adminA", http.StatusOK},
		{"DeleteApplicant", "superadmin", http.StatusOK},
		{"InviteToRoom", "adminB", http.StatusForbidden},
		{"InviteToRoom", "primaryOrgAdmin", http.StatusForbidden},
		{"InviteToRoom", "adminA", http.StatusOK},

		// Staff without a (still existing) company are refused instead of landing in a default one
		{"ListPrograms", "noOrgAdmin", http.StatusForbidden},
		{"ListPrograms", "staleOrgAdmin", http.StatusForbidden},
		{"ListPrograms", "adminA", http.StatusOK},
		{"ListPrograms", "superadmin", http.StatusOK},
		{"CreateProgram", "noOrgAdmin", http.StatusForbidden},
		{"GetOrganization", "noOrgAdmin", http.StatusForbidden},
		{"GetOrganization", "staleOrgAdmin", http.StatusForbidden},
		{"GetOrganization", "adminA", http.StatusOK},
		{"GetOrganization", "superadmin", http.StatusOK},
		{"UpdateOrg", "noOrgAdmin", http.StatusForbidden},
		{"GetTeam", "noOrgAdmin", http.StatusForbidden},
		{"GetTeam", "adminA", http.StatusOK},
		{"ListQuestionSets", "noOrgAdmin", http.StatusForbidden},
		{"CreateSet", "noOrgAdmin", http.StatusForbidden},
	}

	for _, tc := range cases {
		t.Run(tc.call+"/"+tc.caller, func(t *testing.T) {
			e := adminScopeSetup(t)
			c, ok := calls[tc.call]
			if !ok {
				t.Fatalf("unknown call %q", tc.call)
			}
			rec := adminScopeDo(c.fn(e), c.method, c.target(e), c.params(e), c.body(e), who[tc.caller](e))
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d: %s", rec.Code, tc.want, rec.Body.String())
			}
		})
	}
}

// A company admin can't pick another company for a new question set, and only sees their own sets.
func TestAdminOrgScope_QuestionSetOrganization(t *testing.T) {
	e := adminScopeSetup(t)

	rec := adminScopeDo(e.h.CreateQuestionSet, http.MethodPost, "/admin/question-sets?org_id="+e.orgA.String(), nil,
		map[string]any{"name": "Sneaky", "organization_id": e.orgA.String()}, e.adminB)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: status %d %s", rec.Code, rec.Body.String())
	}
	var created model.QuestionSet
	_ = json.Unmarshal(rec.Body.Bytes(), &created)
	if created.OrganizationID == nil || *created.OrganizationID != e.orgB {
		t.Fatalf("set created in %v, want the caller's company %v", created.OrganizationID, e.orgB)
	}

	// A superadmin still chooses the company
	rec = adminScopeDo(e.h.CreateQuestionSet, http.MethodPost, "/admin/question-sets", nil,
		map[string]any{"name": "For A", "organization_id": e.orgA.String()}, e.superadmin)
	_ = json.Unmarshal(rec.Body.Bytes(), &created)
	if rec.Code != http.StatusCreated || created.OrganizationID == nil || *created.OrganizationID != e.orgA {
		t.Fatalf("superadmin create: status %d org %v", rec.Code, created.OrganizationID)
	}

	rec = adminScopeDo(e.h.ListQuestionSets, http.MethodGet, "/admin/question-sets?org_id="+e.orgA.String(), nil, nil, e.adminB)
	if rec.Code != http.StatusOK {
		t.Fatalf("list: status %d %s", rec.Code, rec.Body.String())
	}
	var list struct {
		QuestionSets []model.QuestionSet `json:"question_sets"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &list)
	for _, s := range list.QuestionSets {
		if s.OrganizationID != nil && *s.OrganizationID != e.orgB {
			t.Errorf("company B admin listed %q of company %v", s.Name, *s.OrganizationID)
		}
	}
}

// ListPrograms for a company admin ignores ?org_id and lists only their own company's programs.
func TestAdminOrgScope_ListProgramsIgnoresOrgParam(t *testing.T) {
	e := adminScopeSetup(t)
	rec := adminScopeDo(e.h.ListPrograms, http.MethodGet, "/admin/programs?org_id="+e.orgA.String(), nil, nil, e.adminB)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Programs []model.Program `json:"programs"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	for _, p := range resp.Programs {
		if p.OrganizationID != e.orgB {
			t.Errorf("company B admin listed program %q of company %v", p.Name, p.OrganizationID)
		}
	}
}
