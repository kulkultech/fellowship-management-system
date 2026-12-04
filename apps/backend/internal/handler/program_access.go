package handler

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/kulkul/backend/internal/auth"
	"github.com/kulkul/backend/internal/httpx"
	"github.com/kulkul/backend/internal/middleware"
	"github.com/kulkul/backend/internal/model"
	"github.com/kulkul/backend/internal/repository"
)

// authorizeProgramStaff loads the {programId} program and allows superadmins, admins and reviewers
// of its organization, and mentors assigned to it. It writes the error response when it refuses.
func authorizeProgramStaff(w http.ResponseWriter, r *http.Request, programRepo *repository.ProgramRepository, mentorRepo *repository.MentorRepository) (*model.Program, bool) {
	programID, err := uuid.Parse(chi.URLParam(r, "programId"))
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid program id")
		return nil, false
	}
	claims, ok := middleware.GetUser(r.Context())
	if !ok || claims == nil {
		httpx.Error(w, http.StatusUnauthorized, "unauthorized")
		return nil, false
	}
	program, err := programRepo.GetByID(r.Context(), programID)
	if err != nil || program == nil {
		httpx.Error(w, http.StatusNotFound, "program not found")
		return nil, false
	}

	switch claims.Role {
	case model.RoleSuperadmin:
		return program, true
	case model.RoleOrgAdmin, model.RoleReviewer:
		if claims.OrganizationID != nil && *claims.OrganizationID == program.OrganizationID {
			return program, true
		}
	case model.RoleMentor:
		if mentorRepo != nil {
			if isMentor, err := mentorRepo.IsMentorOfProgram(r.Context(), claims.UserID, programID); err == nil && isMentor {
				return program, true
			}
		}
	}
	httpx.Error(w, http.StatusForbidden, "you do not have access to this program")
	return nil, false
}

// isStaffOfOrg reports whether the caller may manage data that belongs to orgID: superadmins in any
// organization, admins and reviewers only in their own. A caller without an organization is never staff.
func isStaffOfOrg(claims *auth.Claims, orgID uuid.UUID) bool {
	if claims == nil {
		return false
	}
	if claims.Role == model.RoleSuperadmin {
		return true
	}
	if claims.Role != model.RoleOrgAdmin && claims.Role != model.RoleReviewer {
		return false
	}
	return claims.OrganizationID != nil && *claims.OrganizationID != uuid.Nil && *claims.OrganizationID == orgID
}

// requireStaffOfOrg is isStaffOfOrg that writes the refusal. It answers 404 with "<what> not found",
// so another company's records look the same as ones that don't exist.
func requireStaffOfOrg(w http.ResponseWriter, r *http.Request, orgID uuid.UUID, what string) bool {
	claims, ok := middleware.GetUser(r.Context())
	if !ok || claims == nil {
		httpx.Error(w, http.StatusUnauthorized, "unauthorized")
		return false
	}
	if !isStaffOfOrg(claims, orgID) {
		httpx.Error(w, http.StatusNotFound, what+" not found")
		return false
	}
	return true
}

// loadProgramForStaff loads a program by ID for an admin screen: it answers 404 when the program
// doesn't exist or belongs to another organization (see requireStaffOfOrg).
func loadProgramForStaff(w http.ResponseWriter, r *http.Request, programRepo *repository.ProgramRepository, programID uuid.UUID) (*model.Program, bool) {
	program, err := programRepo.GetByID(r.Context(), programID)
	if err != nil || program == nil {
		httpx.Error(w, http.StatusNotFound, "program not found")
		return nil, false
	}
	if !requireStaffOfOrg(w, r, program.OrganizationID, "program") {
		return nil, false
	}
	return program, true
}
