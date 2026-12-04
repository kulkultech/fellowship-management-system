package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/kulkul/backend/internal/auth"
	"github.com/kulkul/backend/internal/calendar"
	"github.com/kulkul/backend/internal/email"
	"github.com/kulkul/backend/internal/holiday"
	"github.com/kulkul/backend/internal/httpx"
	"github.com/kulkul/backend/internal/middleware"
	"github.com/kulkul/backend/internal/model"
	"github.com/kulkul/backend/internal/repository"
	"github.com/kulkul/backend/internal/sessionws"
)

type SessionHandler struct {
	sessionRepo     *repository.SessionRepository
	programRepo     *repository.ProgramRepository
	applicantRepo   *repository.ApplicantRepository
	mentorRepo      *repository.MentorRepository
	userRepo        *repository.UserRepository
	calendarService calendar.Service
	emailService    email.Service
	authService     *auth.Service
	frontendURL     string
	wsHub           *sessionws.Hub
	feedbackRepo    *repository.SessionFeedbackRepository
	activityRepo    *repository.AnalyticsRepository
}

func NewSessionHandler(
	sessionRepo *repository.SessionRepository,
	programRepo *repository.ProgramRepository,
	applicantRepo *repository.ApplicantRepository,
	mentorRepo *repository.MentorRepository,
	userRepo *repository.UserRepository,
	services ...any,
) *SessionHandler {
	h := &SessionHandler{
		sessionRepo:   sessionRepo,
		programRepo:   programRepo,
		applicantRepo: applicantRepo,
		mentorRepo:    mentorRepo,
		userRepo:      userRepo,
		frontendURL:   "http://localhost:5173",
	}

	for _, s := range services {
		switch v := s.(type) {
		case calendar.Service:
			h.calendarService = v
		case email.Service:
			h.emailService = v
		case *auth.Service:
			h.authService = v
		case *sessionws.Hub:
			h.wsHub = v
		case *repository.SessionFeedbackRepository:
			h.feedbackRepo = v
		case string:
			if strings.HasPrefix(v, "http") {
				h.frontendURL = strings.TrimRight(v, "/")
			}
		}
	}

	if h.wsHub == nil {
		h.wsHub = sessionws.NewHub(sessionRepo, slog.Default())
	}
	if h.feedbackRepo == nil {
		h.feedbackRepo = repository.NewSessionFeedbackRepository(nil)
	}

	return h
}

// canManageSessions allows superadmins, admins and reviewers of the program's organization, and
// mentors assigned to the program.
func (h *SessionHandler) canManageSessions(r *http.Request, programID uuid.UUID) bool {
	claims, ok := middleware.GetUser(r.Context())
	if !ok || claims == nil {
		return false
	}
	switch claims.Role {
	case model.RoleSuperadmin:
		return true
	case model.RoleOrgAdmin, model.RoleReviewer:
		if h.programRepo == nil {
			return false
		}
		program, err := h.programRepo.GetByID(r.Context(), programID)
		return err == nil && program != nil && isStaffOfOrg(claims, program.OrganizationID)
	case model.RoleMentor:
		if h.mentorRepo != nil {
			isAssigned, err := h.mentorRepo.IsMentorOfProgram(r.Context(), claims.UserID, programID)
			return err == nil && isAssigned
		}
	}
	return false
}

// loadProgramSession loads the {sessionId} session and answers 404 unless it belongs to programID,
// so a program's staff can't reach another program's sessions through their own program's URL.
func (h *SessionHandler) loadProgramSession(w http.ResponseWriter, r *http.Request, programID, sessionID uuid.UUID) (*model.ProgramSession, bool) {
	sess, err := h.sessionRepo.GetSessionByID(r.Context(), sessionID)
	if err != nil && !errors.Is(err, repository.ErrSessionNotFound) {
		httpx.Error(w, http.StatusInternalServerError, "failed to get session: "+err.Error())
		return nil, false
	}
	if err != nil || sess == nil || sess.ProgramID != programID {
		httpx.Error(w, http.StatusNotFound, "session not found")
		return nil, false
	}
	return sess, true
}

// programApplicantIDs is the set of the program's (not deleted) applicants.
func (h *SessionHandler) programApplicantIDs(ctx context.Context, programID uuid.UUID) (map[uuid.UUID]bool, error) {
	apps, err := h.applicantRepo.ListByProgram(ctx, programID, "")
	if err != nil && !errors.Is(err, repository.ErrApplicantNotFound) {
		return nil, err
	}
	ids := make(map[uuid.UUID]bool, len(apps))
	for _, a := range apps {
		ids[a.ID] = true
	}
	return ids, nil
}

// validSessionMentor reports whether mentorID may lead a session of the program: a mentor assigned
// to it, or an admin or reviewer of the program's organization.
func (h *SessionHandler) validSessionMentor(ctx context.Context, programID, mentorID uuid.UUID) bool {
	if h.mentorRepo != nil {
		if ok, err := h.mentorRepo.IsMentorOfProgram(ctx, mentorID, programID); err == nil && ok {
			return true
		}
	}
	if h.userRepo == nil || h.programRepo == nil {
		return false
	}
	program, err := h.programRepo.GetByID(ctx, programID)
	if err != nil || program == nil {
		return false
	}
	u, err := h.userRepo.GetByID(ctx, mentorID)
	if err != nil || u == nil {
		return false
	}
	return (u.Role == model.RoleOrgAdmin || u.Role == model.RoleReviewer) &&
		u.OrganizationID != nil && *u.OrganizationID == program.OrganizationID
}

// sessionMentor is a program mentor a session can be given. HostsMeet is true when the session's
// Calendar event and Meet room would be created as them, so their joining starts auto-recording.
type sessionMentor struct {
	UserID    uuid.UUID `json:"user_id"`
	Name      string    `json:"user_name"`
	Email     string    `json:"user_email"`
	RoleTitle string    `json:"role_title"`
	HostsMeet bool      `json:"hosts_meet"`
}

// ListSessionMentors handles GET /api/v1/programs/{programId}/sessions/mentors: the program's
// mentors, for picking a session's mentor.
func (h *SessionHandler) ListSessionMentors(w http.ResponseWriter, r *http.Request) {
	programID, err := uuid.Parse(chi.URLParam(r, "programId"))
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid program id")
		return
	}
	if !h.canManageSessions(r, programID) {
		httpx.Error(w, http.StatusForbidden, "unauthorized to manage sessions for this program")
		return
	}
	mentors := []sessionMentor{}
	if h.mentorRepo != nil {
		list, err := h.mentorRepo.ListMentorsByProgram(r.Context(), programID)
		if err != nil {
			httpx.Error(w, http.StatusInternalServerError, "failed to list mentors")
			return
		}
		for _, m := range list {
			hosts := false
			if h.calendarService != nil && m.UserEmail != "" {
				hosts = h.calendarService.HostFor(m.UserEmail) == strings.ToLower(strings.TrimSpace(m.UserEmail))
			}
			mentors = append(mentors, sessionMentor{UserID: m.UserID, Name: m.UserName, Email: m.UserEmail, RoleTitle: m.RoleTitle, HostsMeet: hosts})
		}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"mentors": mentors})
}

// ListSessions handles GET /api/v1/programs/{programId}/sessions
func (h *SessionHandler) ListSessions(w http.ResponseWriter, r *http.Request) {
	programIDStr := chi.URLParam(r, "programId")
	programID, err := uuid.Parse(programIDStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid program id")
		return
	}

	var trackID *uuid.UUID
	trackIDStr := r.URL.Query().Get("track_id")
	if trackIDStr != "" {
		if tid, err := uuid.Parse(trackIDStr); err == nil {
			trackID = &tid
		}
	}

	claims, _ := middleware.GetUser(r.Context())
	var fellowApplicantID *uuid.UUID

	// If candidate/fellow is logged in, find their accepted application
	if claims != nil && (claims.Role == model.RoleCandidate || claims.Role == "") {
		apps, err := h.applicantRepo.ListByEmail(r.Context(), claims.Email)
		if err == nil {
			for _, app := range apps {
				if app.ProgramID == programID && app.CurrentStage == model.StageApprovedForLive {
					appID := app.ID
					fellowApplicantID = &appID
					if trackID == nil && app.TrackID != nil {
						trackID = app.TrackID
					}
					break
				}
			}
		}
	}

	// Only the program's staff and its fellows see its sessions; anyone else gets an empty list.
	var sessions []model.ProgramSession
	if claims != nil && h.canJoinWorkspace(r.Context(), claims, programID) {
		sessions, err = h.sessionRepo.ListSessionsByProgram(r.Context(), programID, trackID, fellowApplicantID)
		if err != nil {
			httpx.Error(w, http.StatusInternalServerError, "failed to list sessions: "+err.Error())
			return
		}
	}
	if sessions == nil {
		sessions = []model.ProgramSession{}
	}
	sortSessions(sessions, r.URL.Query().Get("sort"), time.Now())

	page, paged := httpx.ParsePage(r)
	if !paged {
		httpx.JSON(w, http.StatusOK, map[string]any{"sessions": sessions})
		return
	}

	// One page of the list, optionally searched (?q). A fellow's attendance numbers still count
	// every session, not just this page.
	resp := map[string]any{}
	if fellowApplicantID != nil {
		resp["fellow_stats"] = fellowAttendanceStats(sessions)
	}
	if q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q"))); q != "" {
		matched := make([]model.ProgramSession, 0, len(sessions))
		for _, s := range sessions {
			if sessionMatches(s, q) {
				matched = append(matched, s)
			}
		}
		sessions = matched
	}
	resp["sessions"] = httpx.Slice(sessions, page)
	for k, v := range httpx.PageMeta(page, len(sessions)) {
		resp[k] = v
	}
	httpx.JSON(w, http.StatusOK, resp)
}

func sessionMatches(s model.ProgramSession, q string) bool {
	for _, field := range []string{s.Title, s.Description, string(s.SessionType), s.MentorName, s.TrackName} {
		if strings.Contains(strings.ToLower(field), q) {
			return true
		}
	}
	return false
}

// mentorEmail is the email of the session's mentor among its invitees, "" when it has none.
func mentorEmail(attendees []calendar.Attendee) string {
	for _, a := range attendees {
		if a.Role == "mentor" && strings.TrimSpace(a.Email) != "" {
			return a.Email
		}
	}
	return ""
}

// moveToMentorsCalendar re-creates a session's Calendar event under the account that should host it
// now, when its mentor changed who that is. Meet only starts auto-recording when the host joins, and
// the host is whoever owns the event, so a session taught by a Workspace mentor belongs to them.
// The Meet room comes with the event, so the session gets a new Meet link; the old event is
// cancelled. It reports whether it moved the event; a session with its own (non-Meet) link stays.
func (h *SessionHandler) moveToMentorsCalendar(ctx context.Context, sess *model.ProgramSession, evReq calendar.CreateEventRequest, mentor string) bool {
	current := h.calendarService.HostFor(sess.GoogleCalendarHost)
	want := h.calendarService.HostFor(mentor)
	if want == current || !strings.HasPrefix(sess.MeetingURL, "https://meet.google.com/") {
		return false
	}
	evReq.HostEmail = mentor
	evReq.MeetingURL = ""
	evReq.AutoGenerateMeet = true
	ev, err := h.calendarService.CreateEvent(ctx, evReq)
	if err != nil || ev == nil || ev.Host == "" {
		return false
	}
	_ = h.calendarService.DeleteEvent(ctx, sess.GoogleCalendarEventID, sess.GoogleCalendarHost)
	sess.GoogleCalendarEventID = ev.EventID
	sess.GoogleCalendarHTMLLink = ev.HTMLLink
	sess.GoogleCalendarHost = ev.Host
	if ev.MeetingURL != "" {
		sess.MeetingURL = ev.MeetingURL
	}
	return true
}

// sortSessions orders sessions for ?sort: "newest" (latest start first), "upcoming" (sessions not
// over yet, soonest first, then past ones, most recent first) or, by default, "oldest".
func sortSessions(sessions []model.ProgramSession, order string, now time.Time) {
	switch order {
	case "newest":
		sort.SliceStable(sessions, func(i, j int) bool { return sessions[i].StartTime.After(sessions[j].StartTime) })
	case "upcoming":
		sort.SliceStable(sessions, func(i, j int) bool {
			a, b := sessions[i], sessions[j]
			aOver, bOver := !a.EndTime.After(now), !b.EndTime.After(now)
			if aOver != bOver {
				return !aOver
			}
			if aOver {
				return a.StartTime.After(b.StartTime)
			}
			return a.StartTime.Before(b.StartTime)
		})
	default:
		sort.SliceStable(sessions, func(i, j int) bool { return sessions[i].StartTime.Before(sessions[j].StartTime) })
	}
}

// fellowAttendanceStats counts a fellow's attended (present or late) and awaiting-review sessions.
func fellowAttendanceStats(sessions []model.ProgramSession) map[string]int {
	stats := map[string]int{"total": len(sessions), "attended": 0, "pending": 0}
	for _, s := range sessions {
		if s.FellowAttendance == nil {
			continue
		}
		switch s.FellowAttendance.Status {
		case "present", "late":
			stats["attended"]++
		case "pending_validation":
			stats["pending"]++
		}
	}
	return stats
}

// CreateSessionRequest payload
type CreateSessionRequest struct {
	TrackID                *uuid.UUID        `json:"track_id,omitempty"`
	Title                  string            `json:"title"`
	Description            string            `json:"description"`
	SessionType            model.SessionType `json:"session_type"`
	StartTime              string            `json:"start_time"`
	EndTime                string            `json:"end_time"`
	MeetingURL             string            `json:"meeting_url"`
	RecordingURL           string            `json:"recording_url,omitempty"`
	MentorID               *uuid.UUID        `json:"mentor_id,omitempty"`
	TargetApplicantIDs     []uuid.UUID       `json:"target_applicant_ids,omitempty"`
	SyncIndonesianCalendar *bool             `json:"sync_indonesian_calendar,omitempty"`
	AutoGenerateMeeting    *bool             `json:"auto_generate_meeting,omitempty"`
	SendCalendarInvites    *bool             `json:"send_calendar_invites,omitempty"`
	// Repeat rule (RRULE value, e.g. FREQ=WEEKLY;BYDAY=MO), empty for "Does not repeat",
	// and the IANA time zone it repeats in (defaults to Asia/Jakarta).
	RecurrenceRule string `json:"recurrence_rule,omitempty"`
	TimeZone       string `json:"time_zone,omitempty"`
}

// CreateSession handles POST /api/v1/programs/{programId}/sessions
func (h *SessionHandler) CreateSession(w http.ResponseWriter, r *http.Request) {
	programIDStr := chi.URLParam(r, "programId")
	programID, err := uuid.Parse(programIDStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid program id")
		return
	}

	if !h.canManageSessions(r, programID) {
		httpx.Error(w, http.StatusForbidden, "unauthorized to create sessions for this program")
		return
	}

	var req CreateSessionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid request body: "+err.Error())
		return
	}

	if req.Title == "" {
		httpx.Error(w, http.StatusBadRequest, "session title is required")
		return
	}

	if req.MentorID != nil && !h.validSessionMentor(r.Context(), programID, *req.MentorID) {
		httpx.Error(w, http.StatusBadRequest, "the session's mentor must be a mentor or admin of this program")
		return
	}

	startTime, err := time.Parse(time.RFC3339, req.StartTime)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid start_time format, expected RFC3339: "+err.Error())
		return
	}

	endTime, err := time.Parse(time.RFC3339, req.EndTime)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid end_time format, expected RFC3339: "+err.Error())
		return
	}

	if !endTime.After(startTime) {
		httpx.Error(w, http.StatusBadRequest, "the session must end after it starts")
		return
	}

	syncIndonesian := true
	if req.SyncIndonesianCalendar != nil {
		syncIndonesian = *req.SyncIndonesianCalendar
	}

	isRecurring := strings.TrimSpace(req.RecurrenceRule) != ""
	if syncIndonesian && !isRecurring {
		if isHoliday, holidayName := holiday.IsIndonesianHoliday(startTime); isHoliday {
			httpx.Error(w, http.StatusBadRequest, fmt.Sprintf("cannot schedule session on Indonesian national holiday: %s", holidayName))
			return
		}
	}

	sessionType := req.SessionType
	if sessionType == "" {
		sessionType = model.SessionTypeLiveLecture
	}

	targetIDs := req.TargetApplicantIDs
	if targetIDs == nil {
		targetIDs = []uuid.UUID{}
	}

	autoGenMeeting := true
	if req.AutoGenerateMeeting != nil {
		autoGenMeeting = *req.AutoGenerateMeeting
	}
	// A generated Meet link only exists once Google Calendar creates the event; until then the
	// session has the organizer's own link or none.
	meetingURL := ""
	if !autoGenMeeting {
		meetingURL = calendar.ManualMeetingURL(req.MeetingURL)
	}

	sess := &model.ProgramSession{
		ID:                 uuid.New(),
		ProgramID:          programID,
		TrackID:            req.TrackID,
		Title:              req.Title,
		Description:        req.Description,
		SessionType:        sessionType,
		StartTime:          startTime,
		EndTime:            endTime,
		MeetingURL:         meetingURL,
		RecordingURL:       req.RecordingURL,
		MentorID:           req.MentorID,
		TargetApplicantIDs: targetIDs,
	}

	sendInvites := true
	if req.SendCalendarInvites != nil {
		sendInvites = *req.SendCalendarInvites
	}

	var invitedAttendees []calendar.Attendee
	if h.sessionRepo != nil {
		attendees, _ := h.sessionRepo.GetSessionInvitedAttendees(r.Context(), programID, req.TrackID, targetIDs, req.MentorID)
		invitedAttendees = attendees
	}

	programName := "Fellowship Cohort"
	if h.programRepo != nil {
		if prog, pErr := h.programRepo.GetByID(r.Context(), programID); pErr == nil && prog != nil && prog.Name != "" {
			programName = prog.Name
		}
	}

	trackName := ""
	if len(invitedAttendees) > 0 && invitedAttendees[0].TrackName != "" {
		trackName = invitedAttendees[0].TrackName
	}

	claims, _ := middleware.GetUser(r.Context())
	organizerEmail := ""
	organizerName := ""
	if claims != nil {
		organizerEmail = claims.Email
	}

	if isRecurring {
		h.createRecurringSessions(w, r, sess, req, recurringCreateContext{
			syncIndonesian: syncIndonesian,
			sendInvites:    sendInvites,
			autoGenMeeting: autoGenMeeting,
			attendees:      invitedAttendees,
			programName:    programName,
			trackName:      trackName,
			organizerEmail: organizerEmail,
		})
		return
	}

	var calWebURL string
	if h.calendarService != nil {
		workspaceURL := fmt.Sprintf("%s/sessions/%s/room", h.frontendURL, sess.ID)
		evRes, evErr := h.calendarService.CreateEvent(r.Context(), calendar.CreateEventRequest{
			SessionID:        sess.ID,
			ProgramID:        programID,
			ProgramName:      programName,
			TrackName:        trackName,
			Title:            req.Title,
			Description:      req.Description,
			SessionType:      string(sessionType),
			StartTime:        startTime,
			EndTime:          endTime,
			MeetingURL:       meetingURL,
			AutoGenerateMeet: autoGenMeeting,
			Attendees:        invitedAttendees,
			OrganizerEmail:   organizerEmail,
			OrganizerName:    organizerName,
			WorkspaceURL:     workspaceURL,
			HostEmail:        mentorEmail(invitedAttendees),
		})
		if evErr == nil && evRes != nil {
			sess.GoogleCalendarEventID = evRes.EventID
			sess.GoogleCalendarHost = evRes.Host
			sess.GoogleCalendarHTMLLink = evRes.HTMLLink
			calWebURL = evRes.GoogleCalendarWebURL
			if evRes.MeetingURL != "" {
				sess.MeetingURL = evRes.MeetingURL
			}
		}
	}

	created, err := h.sessionRepo.CreateSession(r.Context(), sess)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "failed to create session: "+err.Error())
		return
	}

	// Dispatch email invitations asynchronously with Google Meet and Google Calendar link
	if sendInvites && h.emailService != nil && len(invitedAttendees) > 0 {
		go func(attendees []calendar.Attendee, sessionCopy *model.ProgramSession, pName, tName, calURL string) {
			for _, att := range attendees {
				if att.Email != "" {
					_ = h.emailService.SendSessionInvitationEmail(att.Email, att.Name, pName, tName, sessionCopy, calURL)
				}
			}
		}(invitedAttendees, created, programName, trackName, calWebURL)
	}

	httpx.JSON(w, http.StatusCreated, created)
}

// GetSession handles GET /api/v1/programs/{programId}/sessions/{sessionId}
func (h *SessionHandler) GetSession(w http.ResponseWriter, r *http.Request) {
	sessionIDStr := chi.URLParam(r, "sessionId")
	sessionID, err := uuid.Parse(sessionIDStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid session id")
		return
	}

	sess, err := h.sessionRepo.GetSessionByID(r.Context(), sessionID)
	if err != nil {
		if errors.Is(err, repository.ErrSessionNotFound) {
			httpx.Error(w, http.StatusNotFound, "session not found")
			return
		}
		httpx.Error(w, http.StatusInternalServerError, "failed to get session: "+err.Error())
		return
	}

	// Only the program's staff and fellows may read it. Under /programs/{programId}/sessions the
	// session must also belong to that program.
	claims, _ := middleware.GetUser(r.Context())
	if programIDStr := chi.URLParam(r, "programId"); programIDStr != "" {
		if programID, err := uuid.Parse(programIDStr); err != nil || programID != sess.ProgramID {
			httpx.Error(w, http.StatusNotFound, "session not found")
			return
		}
	}
	if claims == nil || !h.canJoinWorkspace(r.Context(), claims, sess.ProgramID) {
		httpx.Error(w, http.StatusNotFound, "session not found")
		return
	}

	// The workspace page shows which organization the session belongs to
	resp := struct {
		*model.ProgramSession
		OrganizationID *uuid.UUID `json:"organization_id,omitempty"`
	}{ProgramSession: sess}
	if h.programRepo != nil {
		if prog, err := h.programRepo.GetByID(r.Context(), sess.ProgramID); err == nil && prog != nil {
			resp.OrganizationID = &prog.OrganizationID
		}
	}
	httpx.JSON(w, http.StatusOK, resp)
}

// UpdateSession handles PUT /api/v1/programs/{programId}/sessions/{sessionId}
func (h *SessionHandler) UpdateSession(w http.ResponseWriter, r *http.Request) {
	programIDStr := chi.URLParam(r, "programId")
	programID, err := uuid.Parse(programIDStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid program id")
		return
	}

	sessionIDStr := chi.URLParam(r, "sessionId")
	sessionID, err := uuid.Parse(sessionIDStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid session id")
		return
	}

	if !h.canManageSessions(r, programID) {
		httpx.Error(w, http.StatusForbidden, "unauthorized to update sessions for this program")
		return
	}

	existing, ok := h.loadProgramSession(w, r, programID, sessionID)
	if !ok {
		return
	}

	var req CreateSessionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid request body: "+err.Error())
		return
	}

	// A newly chosen mentor must belong to the program (a mentor kept from before stays allowed).
	if req.MentorID != nil && (existing.MentorID == nil || *existing.MentorID != *req.MentorID) &&
		!h.validSessionMentor(r.Context(), programID, *req.MentorID) {
		httpx.Error(w, http.StatusBadRequest, "the session's mentor must be a mentor or admin of this program")
		return
	}

	// Recurring edits ("This and following events", "All events") and turning a single session
	// into a repeating one are handled separately; "This event" falls through to a normal update.
	scope := r.URL.Query().Get("scope")
	if (existing.SeriesID != nil && (scope == "following" || scope == "all")) ||
		(existing.SeriesID == nil && strings.TrimSpace(req.RecurrenceRule) != "") {
		h.updateRecurringSessions(w, r, existing, req, scope)
		return
	}

	if req.Title != "" {
		existing.Title = req.Title
	}
	existing.Description = req.Description
	if req.SessionType != "" {
		existing.SessionType = req.SessionType
	}
	if req.StartTime != "" {
		st, err := time.Parse(time.RFC3339, req.StartTime)
		if err != nil {
			httpx.Error(w, http.StatusBadRequest, "invalid start_time format: "+err.Error())
			return
		}
		syncIndonesian := true
		if req.SyncIndonesianCalendar != nil {
			syncIndonesian = *req.SyncIndonesianCalendar
		}
		if syncIndonesian {
			if isHoliday, holidayName := holiday.IsIndonesianHoliday(st); isHoliday {
				httpx.Error(w, http.StatusBadRequest, fmt.Sprintf("cannot schedule session on Indonesian national holiday: %s", holidayName))
				return
			}
		}
		existing.StartTime = st
	}
	if req.EndTime != "" {
		et, err := time.Parse(time.RFC3339, req.EndTime)
		if err != nil {
			httpx.Error(w, http.StatusBadRequest, "invalid end_time format: "+err.Error())
			return
		}
		existing.EndTime = et
	}
	if !existing.EndTime.After(existing.StartTime) {
		httpx.Error(w, http.StatusBadRequest, "the session must end after it starts")
		return
	}
	if u := calendar.ManualMeetingURL(req.MeetingURL); u != "" {
		existing.MeetingURL = u
	}
	existing.RecordingURL = req.RecordingURL
	// Who was invited before this edit, so people added now can be sent an invite
	var invitedBefore []calendar.Attendee
	if h.sessionRepo != nil {
		invitedBefore, _ = h.sessionRepo.GetSessionInvitedAttendees(r.Context(), programID, existing.TrackID, existing.TargetApplicantIDs, existing.MentorID)
	}
	existing.MentorID = req.MentorID
	existing.TrackID = req.TrackID
	if req.TargetApplicantIDs != nil {
		existing.TargetApplicantIDs = req.TargetApplicantIDs
	}

	if h.calendarService != nil && existing.GoogleCalendarEventID != "" {
		attendees, _ := h.sessionRepo.GetSessionInvitedAttendees(r.Context(), programID, existing.TrackID, existing.TargetApplicantIDs, existing.MentorID)
		workspaceURL := fmt.Sprintf("%s/sessions/%s/room", h.frontendURL, existing.ID)
		evReq := calendar.CreateEventRequest{
			SessionID:    existing.ID,
			ProgramID:    programID,
			Title:        existing.Title,
			Description:  existing.Description,
			SessionType:  string(existing.SessionType),
			StartTime:    existing.StartTime,
			EndTime:      existing.EndTime,
			MeetingURL:   existing.MeetingURL,
			Attendees:    attendees,
			WorkspaceURL: workspaceURL,
			HostEmail:    existing.GoogleCalendarHost,
		}
		if !h.moveToMentorsCalendar(r.Context(), existing, evReq, mentorEmail(attendees)) {
			_, _ = h.calendarService.UpdateEvent(r.Context(), existing.GoogleCalendarEventID, evReq)
		}
	}

	updated, err := h.sessionRepo.UpdateSession(r.Context(), existing)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "failed to update session: "+err.Error())
		return
	}

	// Fellows (or a mentor) added by this edit get the same invite email as at creation
	sendInvites := req.SendCalendarInvites == nil || *req.SendCalendarInvites
	if sendInvites && h.emailService != nil && h.sessionRepo != nil {
		invitedAfter, _ := h.sessionRepo.GetSessionInvitedAttendees(r.Context(), programID, updated.TrackID, updated.TargetApplicantIDs, updated.MentorID)
		if added := newAttendees(invitedBefore, invitedAfter); len(added) > 0 {
			programName := "Fellowship Cohort"
			if h.programRepo != nil {
				if prog, pErr := h.programRepo.GetByID(r.Context(), programID); pErr == nil && prog != nil && prog.Name != "" {
					programName = prog.Name
				}
			}
			sessionCopy := *updated
			go func(attendees []calendar.Attendee) {
				for _, att := range attendees {
					_ = h.emailService.SendSessionInvitationEmail(att.Email, att.Name, programName, att.TrackName, &sessionCopy, sessionCopy.GoogleCalendarHTMLLink)
				}
			}(added)
		}
	}

	httpx.JSON(w, http.StatusOK, updated)
}

// newAttendees returns the people in after (with an email) who were not in before.
func newAttendees(before, after []calendar.Attendee) []calendar.Attendee {
	had := make(map[string]bool, len(before))
	for _, a := range before {
		had[strings.ToLower(strings.TrimSpace(a.Email))] = true
	}
	var added []calendar.Attendee
	for _, a := range after {
		key := strings.ToLower(strings.TrimSpace(a.Email))
		if key != "" && !had[key] {
			had[key] = true
			added = append(added, a)
		}
	}
	return added
}

// DeleteSession handles DELETE /api/v1/programs/{programId}/sessions/{sessionId}
func (h *SessionHandler) DeleteSession(w http.ResponseWriter, r *http.Request) {
	programIDStr := chi.URLParam(r, "programId")
	programID, err := uuid.Parse(programIDStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid program id")
		return
	}

	sessionIDStr := chi.URLParam(r, "sessionId")
	sessionID, err := uuid.Parse(sessionIDStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid session id")
		return
	}

	if !h.canManageSessions(r, programID) {
		httpx.Error(w, http.StatusForbidden, "unauthorized to delete sessions for this program")
		return
	}

	existing, ok := h.loadProgramSession(w, r, programID, sessionID)
	if !ok {
		return
	}
	if existing.SeriesID != nil {
		h.deleteRecurringSessions(w, r, existing, r.URL.Query().Get("scope"))
		return
	}
	if h.calendarService != nil && existing.GoogleCalendarEventID != "" {
		_ = h.calendarService.DeleteEvent(r.Context(), existing.GoogleCalendarEventID, existing.GoogleCalendarHost)
	}

	if err := h.sessionRepo.DeleteSession(r.Context(), sessionID); err != nil {
		if errors.Is(err, repository.ErrSessionNotFound) {
			httpx.Error(w, http.StatusNotFound, "session not found")
			return
		}
		httpx.Error(w, http.StatusInternalServerError, "failed to delete session: "+err.Error())
		return
	}

	httpx.JSON(w, http.StatusOK, map[string]string{"message": "session deleted successfully"})
}

// GetSessionAttendance handles GET /api/v1/programs/{programId}/sessions/{sessionId}/attendance
func (h *SessionHandler) GetSessionAttendance(w http.ResponseWriter, r *http.Request) {
	programIDStr := chi.URLParam(r, "programId")
	programID, err := uuid.Parse(programIDStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid program id")
		return
	}

	sessionIDStr := chi.URLParam(r, "sessionId")
	sessionID, err := uuid.Parse(sessionIDStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid session id")
		return
	}

	if !h.canManageSessions(r, programID) {
		httpx.Error(w, http.StatusForbidden, "unauthorized to view session attendance")
		return
	}
	if _, ok := h.loadProgramSession(w, r, programID, sessionID); !ok {
		return
	}

	list, err := h.sessionRepo.GetSessionAttendanceList(r.Context(), sessionID)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "failed to get attendance list: "+err.Error())
		return
	}
	if list == nil {
		list = []model.SessionAttendance{}
	}

	httpx.JSON(w, http.StatusOK, map[string]any{
		"attendance": list,
	})
}

// BatchUpdateAttendanceRequest payload
type BatchUpdateAttendanceRequest struct {
	Attendances []struct {
		ApplicantID uuid.UUID              `json:"applicant_id"`
		Status      model.AttendanceStatus `json:"status"`
		Notes       string                 `json:"notes,omitempty"`
	} `json:"attendances"`
}

// BatchUpdateAttendance handles POST /api/v1/programs/{programId}/sessions/{sessionId}/attendance
func (h *SessionHandler) BatchUpdateAttendance(w http.ResponseWriter, r *http.Request) {
	programIDStr := chi.URLParam(r, "programId")
	programID, err := uuid.Parse(programIDStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid program id")
		return
	}

	sessionIDStr := chi.URLParam(r, "sessionId")
	sessionID, err := uuid.Parse(sessionIDStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid session id")
		return
	}

	if !h.canManageSessions(r, programID) {
		httpx.Error(w, http.StatusForbidden, "unauthorized to update session attendance")
		return
	}
	if _, ok := h.loadProgramSession(w, r, programID, sessionID); !ok {
		return
	}

	claims, _ := middleware.GetUser(r.Context())
	markedBy := claims.UserID

	var req BatchUpdateAttendanceRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid request body: "+err.Error())
		return
	}

	// Every fellow marked must be an applicant of this program
	inProgram, err := h.programApplicantIDs(r.Context(), programID)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "failed to verify fellows: "+err.Error())
		return
	}
	for _, a := range req.Attendances {
		if !inProgram[a.ApplicantID] {
			httpx.Error(w, http.StatusBadRequest, "applicant "+a.ApplicantID.String()+" is not in this program")
			return
		}
	}

	var toUpdate []model.SessionAttendance
	for _, a := range req.Attendances {
		toUpdate = append(toUpdate, model.SessionAttendance{
			SessionID:   sessionID,
			ApplicantID: a.ApplicantID,
			Status:      a.Status,
			Notes:       a.Notes,
		})
	}

	if err := h.sessionRepo.BatchUpdateAttendance(r.Context(), sessionID, toUpdate, markedBy); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "failed to update attendance: "+err.Error())
		return
	}

	httpx.JSON(w, http.StatusOK, map[string]string{"message": "attendance updated successfully"})
}

// FellowCheckInRequest payload
type FellowCheckInRequest struct {
	ProofImageURL string `json:"proof_image_url"`
	Notes         string `json:"notes,omitempty"`
}

// FellowCheckIn handles POST /api/v1/programs/{programId}/sessions/{sessionId}/check-in
func (h *SessionHandler) FellowCheckIn(w http.ResponseWriter, r *http.Request) {
	programIDStr := chi.URLParam(r, "programId")
	programID, err := uuid.Parse(programIDStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid program id")
		return
	}

	sessionIDStr := chi.URLParam(r, "sessionId")
	sessionID, err := uuid.Parse(sessionIDStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid session id")
		return
	}

	claims, ok := middleware.GetUser(r.Context())
	if !ok || claims == nil {
		httpx.Error(w, http.StatusUnauthorized, "must be logged in to check into a session")
		return
	}

	// Verify fellow is accepted into this program
	apps, err := h.applicantRepo.ListByEmail(r.Context(), claims.Email)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "failed to verify applicant record: "+err.Error())
		return
	}

	var acceptedApp *model.Applicant
	for _, app := range apps {
		if app.ProgramID == programID && app.CurrentStage == model.StageApprovedForLive {
			cp := app
			acceptedApp = &cp
			break
		}
	}

	if acceptedApp == nil {
		httpx.Error(w, http.StatusForbidden, "only accepted fellows in this cohort may check in")
		return
	}

	// Verify session and student targeting
	sess, err := h.sessionRepo.GetSessionByID(r.Context(), sessionID)
	if err != nil || sess.ProgramID != programID {
		httpx.Error(w, http.StatusNotFound, "session not found for this program")
		return
	}

	if len(sess.TargetApplicantIDs) > 0 {
		isTargeted := false
		for _, tid := range sess.TargetApplicantIDs {
			if tid == acceptedApp.ID {
				isTargeted = true
				break
			}
		}
		if !isTargeted {
			httpx.Error(w, http.StatusForbidden, "you are not invited to this session")
			return
		}
	}

	var req FellowCheckInRequest
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}

	proofURL := strings.TrimSpace(req.ProofImageURL)
	if proofURL == "" {
		httpx.Error(w, http.StatusBadRequest, "screenshot proof is required to validate attendance")
		return
	}

	att, err := h.sessionRepo.FellowCheckIn(r.Context(), sessionID, acceptedApp.ID, proofURL, strings.TrimSpace(req.Notes))
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "failed to check in: "+err.Error())
		return
	}

	httpx.JSON(w, http.StatusOK, map[string]any{
		"message":    "attendance proof submitted successfully, awaiting mentor validation",
		"attendance": att,
	})
}

// ValidateAttendanceRequest payload
type ValidateAttendanceRequest struct {
	Status model.AttendanceStatus `json:"status"`
	Notes  string                 `json:"notes,omitempty"`
}

// ValidateAttendance handles POST /api/v1/programs/{programId}/sessions/{sessionId}/attendance/{applicantId}/validate
func (h *SessionHandler) ValidateAttendance(w http.ResponseWriter, r *http.Request) {
	programIDStr := chi.URLParam(r, "programId")
	programID, err := uuid.Parse(programIDStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid program id")
		return
	}

	sessionIDStr := chi.URLParam(r, "sessionId")
	sessionID, err := uuid.Parse(sessionIDStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid session id")
		return
	}

	applicantIDStr := chi.URLParam(r, "applicantId")
	applicantID, err := uuid.Parse(applicantIDStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid applicant id")
		return
	}

	if !h.canManageSessions(r, programID) {
		httpx.Error(w, http.StatusForbidden, "unauthorized to validate attendance for this program")
		return
	}
	if _, ok := h.loadProgramSession(w, r, programID, sessionID); !ok {
		return
	}
	if app, err := h.applicantRepo.GetByID(r.Context(), applicantID); err != nil || app == nil || app.ProgramID != programID {
		httpx.Error(w, http.StatusNotFound, "applicant not found in this program")
		return
	}

	claims, _ := middleware.GetUser(r.Context())
	markedBy := claims.UserID

	var req ValidateAttendanceRequest
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}

	if req.Status == "" {
		req.Status = model.AttendanceStatusPresent
	}

	switch req.Status {
	case model.AttendanceStatusPresent, model.AttendanceStatusLate, model.AttendanceStatusAbsent, model.AttendanceStatusExcused:
		// valid
	default:
		httpx.Error(w, http.StatusBadRequest, "invalid attendance status: must be present, late, absent, or excused")
		return
	}

	att, err := h.sessionRepo.ValidateAttendance(r.Context(), sessionID, applicantID, req.Status, strings.TrimSpace(req.Notes), markedBy)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "failed to validate attendance: "+err.Error())
		return
	}

	httpx.JSON(w, http.StatusOK, map[string]any{
		"message":    "attendance validated successfully",
		"attendance": att,
	})
}

// GetAttendanceSummary handles GET /api/v1/programs/{programId}/attendance-summary
func (h *SessionHandler) GetAttendanceSummary(w http.ResponseWriter, r *http.Request) {
	programIDStr := chi.URLParam(r, "programId")
	programID, err := uuid.Parse(programIDStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid program id")
		return
	}

	if !h.canManageSessions(r, programID) {
		httpx.Error(w, http.StatusForbidden, "unauthorized to view program attendance summary")
		return
	}

	summaries, err := h.sessionRepo.GetFellowAttendanceSummary(r.Context(), programID)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "failed to get attendance summary: "+err.Error())
		return
	}
	if summaries == nil {
		summaries = []model.FellowAttendanceSummary{}
	}

	page, paged := httpx.ParsePage(r)
	if !paged {
		httpx.JSON(w, http.StatusOK, map[string]any{
			"summaries": summaries,
		})
		return
	}

	// Cohort totals cover every fellow; the search and status filter only narrow the table.
	rates := make([]int, len(summaries))
	statuses := make([]string, len(summaries))
	for i, s := range summaries {
		rates[i], statuses[i] = s.AttendanceRate, s.Status
	}
	q := httpx.SearchQuery(r)
	status := r.URL.Query().Get("status")
	matched := make([]model.FellowAttendanceSummary, 0, len(summaries))
	for _, s := range summaries {
		if status != "" && s.Status != status {
			continue
		}
		if httpx.Matches(q, s.FullName, s.Email, s.TrackName) {
			matched = append(matched, s)
		}
	}
	resp := map[string]any{
		"summaries": httpx.Slice(matched, page),
		"metrics":   attendanceMetrics(rates, statuses),
	}
	httpx.AddPageMeta(resp, page, len(matched))
	httpx.JSON(w, http.StatusOK, resp)
}

// attendanceMetrics sums up a whole roster: head count, average rate and how many are in
// each status. avg_attendance_rate is null when there is nobody to average.
func attendanceMetrics(rates []int, statuses []string) map[string]any {
	m := map[string]any{"total": len(rates), "good": 0, "warning": 0, "at_risk": 0, "avg_attendance_rate": nil}
	sum := 0
	for i, rate := range rates {
		sum += rate
		switch statuses[i] {
		case "Good":
			m["good"] = m["good"].(int) + 1
		case "Warning":
			m["warning"] = m["warning"].(int) + 1
		default:
			m["at_risk"] = m["at_risk"].(int) + 1
		}
	}
	if len(rates) > 0 {
		m["avg_attendance_rate"] = int(math.Round(float64(sum) / float64(len(rates))))
	}
	return m
}

// GetHolidays handles GET /api/v1/holidays?year=2026
func (h *SessionHandler) GetHolidays(w http.ResponseWriter, r *http.Request) {
	yearStr := r.URL.Query().Get("year")
	year := time.Now().Year()
	if yearStr != "" {
		if y, err := strconv.Atoi(yearStr); err == nil {
			year = y
		}
	}
	holidays := holiday.GetHolidays(year)
	httpx.JSON(w, http.StatusOK, holidays)
}

// HandleWorkspaceWS handles WebSocket connections for real-time Whiteboard & Code Studio collaboration
func (h *SessionHandler) HandleWorkspaceWS(w http.ResponseWriter, r *http.Request) {
	sessionIDStr := chi.URLParam(r, "sessionId")
	sessionID, err := uuid.Parse(sessionIDStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid session id")
		return
	}

	claims := h.resolveClaims(r)
	if claims == nil {
		httpx.Error(w, http.StatusUnauthorized, "sign in to join the session workspace")
		return
	}

	session, err := h.sessionRepo.GetSessionByID(r.Context(), sessionID)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "session not found")
		return
	}
	if !h.canJoinWorkspace(r.Context(), claims, session.ProgramID) {
		httpx.Error(w, http.StatusForbidden, "you are not a member of this session's program")
		return
	}

	userName := claims.Email
	if u, err := h.userRepo.GetByID(r.Context(), claims.UserID); err == nil && u != nil && u.Name != "" {
		userName = u.Name
	}
	userRole := claims.Role
	if userRole == "" {
		userRole = model.RoleCandidate
	}

	h.wsHub.ServeWebSocket(w, r, sessionID, claims.UserID.String(), userName, userRole)
}

// resolveClaims returns the signed-in user from the auth middleware, the auth cookie, or a ?token=
// query parameter (browsers cannot set headers on WebSocket requests).
func (h *SessionHandler) resolveClaims(r *http.Request) *auth.Claims {
	if claims, ok := middleware.GetUser(r.Context()); ok && claims != nil {
		return claims
	}
	tokenStr := ""
	if cookie, err := r.Cookie(auth.AuthCookieName); err == nil && cookie.Value != "" {
		tokenStr = cookie.Value
	} else if qToken := r.URL.Query().Get("token"); qToken != "" {
		tokenStr = qToken
	}
	if tokenStr == "" || h.authService == nil {
		return nil
	}
	claims, err := h.authService.ValidateToken(tokenStr)
	if err != nil {
		return nil
	}
	return claims
}

// canJoinWorkspace allows superadmins, the program organization's admins and reviewers, mentors
// assigned to the program, and fellows admitted into the program.
func (h *SessionHandler) canJoinWorkspace(ctx context.Context, claims *auth.Claims, programID uuid.UUID) bool {
	switch claims.Role {
	case model.RoleSuperadmin:
		return true
	case model.RoleOrgAdmin, model.RoleReviewer:
		program, err := h.programRepo.GetByID(ctx, programID)
		return err == nil && program != nil && claims.OrganizationID != nil && *claims.OrganizationID == program.OrganizationID
	case model.RoleMentor:
		if h.mentorRepo == nil {
			return false
		}
		isMentor, err := h.mentorRepo.IsMentorOfProgram(ctx, claims.UserID, programID)
		return err == nil && isMentor
	default:
		if claims.Email == "" {
			return false
		}
		apps, err := h.applicantRepo.ListByEmail(ctx, claims.Email)
		if err != nil {
			return false
		}
		for _, app := range apps {
			if app.ProgramID != programID || app.DeletedAt != nil {
				continue
			}
			if app.CurrentStage == model.StageApprovedForLive || app.CurrentStage == model.StageCompleted || app.ProgramRoomInvitedAt != nil {
				return true
			}
		}
		return false
	}
}

// canEditWorkspaceDirectly allows only staff of the program to overwrite the stored workspace.
func (h *SessionHandler) canEditWorkspaceDirectly(ctx context.Context, claims *auth.Claims, programID uuid.UUID) bool {
	if claims.Role == model.RoleCandidate || claims.Role == "" {
		return false
	}
	return h.canJoinWorkspace(ctx, claims, programID)
}

// GetWorkspaceState handles GET /api/v1/sessions/{sessionId}/workspace
func (h *SessionHandler) GetWorkspaceState(w http.ResponseWriter, r *http.Request) {
	sessionIDStr := chi.URLParam(r, "sessionId")
	sessionID, err := uuid.Parse(sessionIDStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid session id")
		return
	}

	claims := h.resolveClaims(r)
	if claims == nil {
		httpx.Error(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	session, err := h.sessionRepo.GetSessionByID(r.Context(), sessionID)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "session not found")
		return
	}
	if !h.canJoinWorkspace(r.Context(), claims, session.ProgramID) {
		httpx.Error(w, http.StatusForbidden, "you are not a member of this session's program")
		return
	}

	state, err := h.sessionRepo.GetWorkspaceState(r.Context(), sessionID)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "session workspace not found")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(state)
}

// UpdateWorkspaceState handles PUT /api/v1/sessions/{sessionId}/workspace
func (h *SessionHandler) UpdateWorkspaceState(w http.ResponseWriter, r *http.Request) {
	sessionIDStr := chi.URLParam(r, "sessionId")
	sessionID, err := uuid.Parse(sessionIDStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid session id")
		return
	}

	claims := h.resolveClaims(r)
	if claims == nil {
		httpx.Error(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	session, err := h.sessionRepo.GetSessionByID(r.Context(), sessionID)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "session not found")
		return
	}
	if !h.canEditWorkspaceDirectly(r.Context(), claims, session.ProgramID) {
		httpx.Error(w, http.StatusForbidden, "only mentors and admins of this program can update the workspace")
		return
	}

	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 8<<20))
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "failed to read request body")
		return
	}

	if err := h.sessionRepo.UpdateWorkspaceState(r.Context(), sessionID, json.RawMessage(body)); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "failed to update workspace state")
		return
	}

	httpx.JSON(w, http.StatusOK, map[string]string{"status": "ok"})
}
