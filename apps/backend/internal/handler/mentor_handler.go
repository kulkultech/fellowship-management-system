package handler

import (
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/kulkul/backend/internal/httpx"
	"github.com/kulkul/backend/internal/middleware"
	"github.com/kulkul/backend/internal/model"
	"github.com/kulkul/backend/internal/repository"
)

type MentorHandler struct {
	mentorRepo    *repository.MentorRepository
	userRepo      *repository.UserRepository
	programRepo   *repository.ProgramRepository
	applicantRepo *repository.ApplicantRepository

	// Optional (see WithProgress): fellows' scores, assignment grades and attendance
	submissionRepo *repository.SubmissionRepository
	aiRepo         *repository.AIInterviewRepository
	assignmentRepo *repository.AssignmentRepository
	sessionRepo    *repository.SessionRepository
}

func NewMentorHandler(
	mentorRepo *repository.MentorRepository,
	userRepo *repository.UserRepository,
	programRepo *repository.ProgramRepository,
	applicantRepo *repository.ApplicantRepository,
) *MentorHandler {
	return &MentorHandler{
		mentorRepo:    mentorRepo,
		userRepo:      userRepo,
		programRepo:   programRepo,
		applicantRepo: applicantRepo,
	}
}

// GetOverview handles GET /api/v1/mentor/overview
func (h *MentorHandler) GetOverview(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.GetUser(r.Context())
	if !ok || claims == nil {
		httpx.JSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}

	user, err := h.userRepo.GetByID(r.Context(), claims.UserID)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "user profile not found")
		return
	}

	overview, err := h.mentorRepo.GetOverview(r.Context(), user)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "failed to load mentor overview: "+err.Error())
		return
	}

	httpx.JSON(w, http.StatusOK, overview)
}

// ListPrograms handles GET /api/v1/mentor/programs
func (h *MentorHandler) ListPrograms(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.GetUser(r.Context())
	if !ok || claims == nil {
		httpx.JSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}

	// Superadmins / Org admins can see programs for the organization
	if claims.Role == model.RoleSuperadmin || claims.Role == model.RoleOrgAdmin {
		programs, err := h.mentorRepo.ListProgramsByMentor(r.Context(), claims.UserID)
		if err != nil {
			httpx.Error(w, http.StatusInternalServerError, "failed to list mentor programs: "+err.Error())
			return
		}
		// If org admin has no specific mentor assignment, list their org programs as fallback
		if len(programs) == 0 && claims.OrganizationID != nil {
			orgPrograms, err := h.programRepo.ListByOrg(r.Context(), *claims.OrganizationID)
			if err == nil {
				for _, p := range orgPrograms {
					programs = append(programs, &model.MentorProgramSummary{
						ProgramID:      p.ID,
						ProgramSlug:    p.Slug,
						ProgramName:    p.Name,
						Description:    p.Description,
						ImageURL:       p.ImageURL,
						OrganizationID: p.OrganizationID,
						RoleTitle:      "Administrator / Lead Mentor",
						OpenDate:       p.OpenDate,
						EndDate:        p.EndDate,
					})
				}
			}
		}
		httpx.JSON(w, http.StatusOK, map[string]any{
			"programs": programs,
		})
		return
	}

	programs, err := h.mentorRepo.ListProgramsByMentor(r.Context(), claims.UserID)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "failed to list mentor programs: "+err.Error())
		return
	}

	httpx.JSON(w, http.StatusOK, map[string]any{
		"programs": programs,
	})
}

// ListFellows handles GET /api/v1/mentor/programs/{id}/fellows
func (h *MentorHandler) ListFellows(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.GetUser(r.Context())
	if !ok || claims == nil {
		httpx.JSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}

	programIDStr := chi.URLParam(r, "id")
	programID, err := uuid.Parse(programIDStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid program id")
		return
	}

	ctx := r.Context()

	program, err := h.programRepo.GetByID(ctx, programID)
	if err != nil || program == nil {
		httpx.Error(w, http.StatusNotFound, "program not found")
		return
	}

	// Verify authorization: must be superadmin, org_admin of program org, or assigned mentor
	switch claims.Role {
	case model.RoleSuperadmin:
	case model.RoleOrgAdmin:
		if !isStaffOfOrg(claims, program.OrganizationID) {
			httpx.Error(w, http.StatusNotFound, "program not found")
			return
		}
	default:
		isMentor, err := h.mentorRepo.IsMentorOfProgram(ctx, claims.UserID, programID)
		if err != nil || !isMentor {
			httpx.Error(w, http.StatusForbidden, "you are not an assigned mentor for this program")
			return
		}
	}

	applicants, err := h.applicantRepo.ListByProgram(ctx, programID, "")
	if err != nil {
		if errors.Is(err, repository.ErrApplicantNotFound) {
			applicants = []model.Applicant{}
		} else {
			httpx.Error(w, http.StatusInternalServerError, "failed to list fellows: "+err.Error())
			return
		}
	}

	// Only applicants admitted into the cohort, not everyone who applied
	fellows := make([]model.Applicant, 0, len(applicants))
	for _, a := range applicants {
		if isProgramFellow(a) {
			fellows = append(fellows, a)
		}
	}

	resp := map[string]any{
		"program": map[string]any{
			"id":   program.ID,
			"slug": program.Slug,
			"name": program.Name,
		},
		"fellows": fellows,
		"count":   len(fellows),
	}
	// With ?page / ?page_size: one page of fellows, optionally searched (?q)
	if page, ok := httpx.ParsePage(r); ok {
		if q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q"))); q != "" {
			matched := make([]model.Applicant, 0, len(fellows))
			for _, f := range fellows {
				for _, field := range []string{f.FullName, f.Email, f.University, f.Major} {
					if strings.Contains(strings.ToLower(field), q) {
						matched = append(matched, f)
						break
					}
				}
			}
			fellows = matched
		}
		resp["fellows"] = h.withProgress(ctx, programID, httpx.Slice(fellows, page))
		resp["count"] = len(fellows)
		for k, v := range httpx.PageMeta(page, len(fellows)) {
			resp[k] = v
		}
	} else {
		resp["fellows"] = h.withProgress(ctx, programID, fellows)
	}
	httpx.JSON(w, http.StatusOK, resp)
}
