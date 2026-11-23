package handler

import (
	"log/slog"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/kulkul/backend/internal/httpx"
	"github.com/kulkul/backend/internal/middleware"
	"github.com/kulkul/backend/internal/repository"
)

// WithActivity lets the workspace record who opens it and each code run, for program analytics.
func (h *SessionHandler) WithActivity(repo *repository.AnalyticsRepository) *SessionHandler {
	h.activityRepo = repo
	return h
}

type workspaceActivityRequest struct {
	Kind     string `json:"kind"`     // join | code_run
	Language string `json:"language"` // code_run only
	OK       *bool  `json:"ok"`       // code_run only: false when the run printed an error
}

// RecordWorkspaceActivity handles POST /api/v1/sessions/{sessionId}/activity. Anyone who may join
// the workspace can record their own activity; the answer is 204 either way it is stored.
func (h *SessionHandler) RecordWorkspaceActivity(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.GetUser(r.Context())
	if !ok || claims == nil {
		httpx.Error(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	sessionID, err := uuid.Parse(chi.URLParam(r, "sessionId"))
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid session id")
		return
	}
	var req workspaceActivityRequest
	if err := httpx.Decode(w, r, &req); err != nil {
		httpx.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	activity := repository.WorkspaceActivity{SessionID: sessionID, UserID: claims.UserID, Role: claims.Role, Kind: req.Kind, OK: true}
	switch req.Kind {
	case repository.WorkspaceActivityJoin:
	case repository.WorkspaceActivityCodeRun:
		activity.Language = strings.ToLower(strings.TrimSpace(req.Language))
		if activity.Language == "" || len(activity.Language) > 32 {
			httpx.Error(w, http.StatusBadRequest, "language is required for a code run")
			return
		}
		if req.OK != nil {
			activity.OK = *req.OK
		}
	default:
		httpx.Error(w, http.StatusBadRequest, "kind must be join or code_run")
		return
	}

	session, err := h.sessionRepo.GetSessionByID(r.Context(), sessionID)
	if err != nil || session == nil {
		httpx.Error(w, http.StatusNotFound, "session not found")
		return
	}
	if !h.canJoinWorkspace(r.Context(), claims, session.ProgramID) {
		httpx.Error(w, http.StatusForbidden, "you are not a member of this session's program")
		return
	}
	activity.ProgramID = session.ProgramID

	if h.activityRepo != nil {
		if err := h.activityRepo.RecordWorkspaceActivity(r.Context(), activity); err != nil {
			// Analytics must never get in the way of the class
			slog.Warn("workspace activity not recorded", slog.Any("error", err))
		}
	}
	w.WriteHeader(http.StatusNoContent)
}
