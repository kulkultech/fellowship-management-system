package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/kulkul/backend/internal/calendar"
	"github.com/kulkul/backend/internal/model"
)

var (
	ErrSessionNotFound    = errors.New("session not found")
	ErrAttendanceNotFound = errors.New("attendance record not found")
)

type SessionRepository struct {
	pool           *pgxpool.Pool
	mu             sync.RWMutex
	memSessions    map[uuid.UUID]*model.ProgramSession
	memAttendances map[string]*model.SessionAttendance // key: session_id + ":" + applicant_id
	memMentorAtt   map[string]*model.MentorAttendance  // key: session_id + ":" + user_id
	memSeries      map[uuid.UUID]*model.SessionSeries
	memSharedURL   map[uuid.UUID]string // session → recording link still open to anyone with it
	appRepo        *ApplicantRepository // for memory fallback joins
}

func NewSessionRepository(pool *pgxpool.Pool, appRepo *ApplicantRepository) *SessionRepository {
	return &SessionRepository{
		pool:           pool,
		memSessions:    make(map[uuid.UUID]*model.ProgramSession),
		memAttendances: make(map[string]*model.SessionAttendance),
		memMentorAtt:   make(map[string]*model.MentorAttendance),
		memSeries:      make(map[uuid.UUID]*model.SessionSeries),
		memSharedURL:   make(map[uuid.UUID]string),
		appRepo:        appRepo,
	}
}

func (r *SessionRepository) CreateSession(ctx context.Context, s *model.ProgramSession) (*model.ProgramSession, error) {
	if s.ID == uuid.Nil {
		s.ID = uuid.New()
	}
	now := time.Now()
	s.CreatedAt = now
	s.UpdatedAt = now
	if s.TargetApplicantIDs == nil {
		s.TargetApplicantIDs = []uuid.UUID{}
	}

	if r.pool == nil {
		r.mu.Lock()
		defer r.mu.Unlock()
		cp := *s
		r.memSessions[s.ID] = &cp
		return &cp, nil
	}

	rawTargets, _ := json.Marshal(s.TargetApplicantIDs)
	if len(rawTargets) == 0 {
		rawTargets = []byte("[]")
	}

	query := `
		INSERT INTO program_sessions (
			id, program_id, track_id, title, description, session_type,
			start_time, end_time, meeting_url, recording_url, mentor_id,
			target_applicant_ids, google_calendar_event_id, google_calendar_html_link,
			created_at, updated_at, series_id, google_calendar_host
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18)
		RETURNING id, program_id, track_id, title, description, session_type,
			start_time, end_time, meeting_url, recording_url, mentor_id,
			target_applicant_ids, COALESCE(google_calendar_event_id, ''), COALESCE(google_calendar_html_link, ''),
			created_at, updated_at, series_id, google_calendar_host
	`
	var res model.ProgramSession
	var resRawTargets []byte
	err := r.pool.QueryRow(ctx, query,
		s.ID, s.ProgramID, s.TrackID, s.Title, s.Description, string(s.SessionType),
		s.StartTime, s.EndTime, s.MeetingURL, s.RecordingURL, s.MentorID,
		rawTargets, s.GoogleCalendarEventID, s.GoogleCalendarHTMLLink,
		s.CreatedAt, s.UpdatedAt, s.SeriesID, s.GoogleCalendarHost,
	).Scan(
		&res.ID, &res.ProgramID, &res.TrackID, &res.Title, &res.Description, &res.SessionType,
		&res.StartTime, &res.EndTime, &res.MeetingURL, &res.RecordingURL, &res.MentorID,
		&resRawTargets, &res.GoogleCalendarEventID, &res.GoogleCalendarHTMLLink,
		&res.CreatedAt, &res.UpdatedAt, &res.SeriesID, &res.GoogleCalendarHost,
	)
	if err != nil {
		return nil, fmt.Errorf("session_repo: create: %w", err)
	}
	if len(resRawTargets) > 0 {
		_ = json.Unmarshal(resRawTargets, &res.TargetApplicantIDs)
	}
	if res.TargetApplicantIDs == nil {
		res.TargetApplicantIDs = []uuid.UUID{}
	}
	return &res, nil
}

func (r *SessionRepository) GetSessionByID(ctx context.Context, id uuid.UUID) (*model.ProgramSession, error) {
	if r.pool == nil {
		r.mu.RLock()
		defer r.mu.RUnlock()
		s, ok := r.memSessions[id]
		if !ok {
			return nil, ErrSessionNotFound
		}
		cp := *s
		if cp.TargetApplicantIDs == nil {
			cp.TargetApplicantIDs = []uuid.UUID{}
		}
		r.fillMemSeries(&cp)
		return &cp, nil
	}

	query := `
		SELECT s.id, s.program_id, s.track_id, COALESCE(t.name, ''), s.title, s.description, s.session_type,
			s.start_time, s.end_time, s.meeting_url, s.recording_url, s.mentor_id, COALESCE(u.name, ''),
			COALESCE(s.target_applicant_ids, '[]'::jsonb),
			COALESCE(s.google_calendar_event_id, ''), COALESCE(s.google_calendar_html_link, ''), s.google_calendar_host,
			COALESCE(s.workspace_state, '{}'::jsonb),
			s.created_at, s.updated_at,
			s.series_id, COALESCE(ss.rrule, ''), COALESCE(ss.timezone, ''),
			s.ended_at, COALESCE(eu.name, '')
		FROM program_sessions s
		LEFT JOIN program_tracks t ON s.track_id = t.id
		LEFT JOIN users u ON s.mentor_id = u.id
		LEFT JOIN session_series ss ON ss.id = s.series_id
		LEFT JOIN users eu ON eu.id = s.ended_by
		WHERE s.id = $1
	`
	var res model.ProgramSession
	var rawTargets []byte
	var rawWorkspace []byte
	err := r.pool.QueryRow(ctx, query, id).Scan(
		&res.ID, &res.ProgramID, &res.TrackID, &res.TrackName, &res.Title, &res.Description, &res.SessionType,
		&res.StartTime, &res.EndTime, &res.MeetingURL, &res.RecordingURL, &res.MentorID, &res.MentorName,
		&rawTargets, &res.GoogleCalendarEventID, &res.GoogleCalendarHTMLLink, &res.GoogleCalendarHost,
		&rawWorkspace,
		&res.CreatedAt, &res.UpdatedAt,
		&res.SeriesID, &res.RecurrenceRule, &res.RecurrenceTimezone,
		&res.EndedAt, &res.EndedByName,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrSessionNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("session_repo: get by id: %w", err)
	}
	if len(rawTargets) > 0 {
		_ = json.Unmarshal(rawTargets, &res.TargetApplicantIDs)
	}
	if res.TargetApplicantIDs == nil {
		res.TargetApplicantIDs = []uuid.UUID{}
	}
	if len(rawWorkspace) > 0 {
		res.WorkspaceState = json.RawMessage(rawWorkspace)
	} else {
		res.WorkspaceState = json.RawMessage("{}")
	}
	describeRecurrence(&res)
	return &res, nil
}

func (r *SessionRepository) ListSessionsByProgram(ctx context.Context, programID uuid.UUID, trackID *uuid.UUID, fellowApplicantID *uuid.UUID) ([]model.ProgramSession, error) {
	if r.pool == nil {
		r.mu.RLock()
		defer r.mu.RUnlock()
		var list []model.ProgramSession
		for _, s := range r.memSessions {
			if s.ProgramID == programID {
				if trackID != nil && s.TrackID != nil && *s.TrackID != *trackID {
					continue
				}
				// If fellow context, check student targeting
				if fellowApplicantID != nil && len(s.TargetApplicantIDs) > 0 {
					matched := false
					for _, tid := range s.TargetApplicantIDs {
						if tid == *fellowApplicantID {
							matched = true
							break
						}
					}
					if !matched {
						continue
					}
				}
				cp := *s
				if cp.TargetApplicantIDs == nil {
					cp.TargetApplicantIDs = []uuid.UUID{}
				}
				r.fillMemSeries(&cp)

				// Calculate memory attendances
				total := 0
				present := 0
				late := 0
				absent := 0
				excused := 0
				pending := 0
				for key, att := range r.memAttendances {
					if att.SessionID == s.ID {
						total++
						switch att.Status {
						case model.AttendanceStatusPresent:
							present++
						case model.AttendanceStatusLate:
							late++
						case model.AttendanceStatusAbsent:
							absent++
						case model.AttendanceStatusExcused:
							excused++
						case model.AttendanceStatusPendingValidation:
							pending++
						}
					}
					if fellowApplicantID != nil && key == fmt.Sprintf("%s:%s", s.ID, *fellowApplicantID) {
						attCp := *att
						cp.FellowAttendance = &attCp
					}
				}
				cp.TotalFellows = total
				cp.PresentCount = present
				cp.LateCount = late
				cp.AbsentCount = absent
				cp.ExcusedCount = excused
				cp.PendingCount = pending
				if total > 0 {
					cp.AttendanceRate = int(math.Round(float64(present+late) / float64(total) * 100))
				}

				list = append(list, cp)
			}
		}
		return list, nil
	}

	query := `
		SELECT s.id, s.program_id, s.track_id, COALESCE(t.name, ''), s.title, s.description, s.session_type,
			s.start_time, s.end_time, s.meeting_url, s.recording_url, s.mentor_id, COALESCE(u.name, ''),
			COALESCE(s.target_applicant_ids, '[]'::jsonb),
			COALESCE(s.google_calendar_event_id, ''), COALESCE(s.google_calendar_html_link, ''),
			s.created_at, s.updated_at,
			COALESCE(att_stats.total_fellows, 0),
			COALESCE(att_stats.present_count, 0),
			COALESCE(att_stats.late_count, 0),
			COALESCE(att_stats.absent_count, 0),
			COALESCE(att_stats.excused_count, 0),
			COALESCE(att_stats.pending_count, 0),
			fa.id, fa.status, fa.checked_in_at, fa.marked_by, COALESCE(fa.notes, ''), COALESCE(fa.proof_image_url, ''),
			s.series_id, COALESCE(ss.rrule, ''), COALESCE(ss.timezone, ''),
			s.ended_at, COALESCE(eu.name, '')
		FROM program_sessions s
		LEFT JOIN program_tracks t ON s.track_id = t.id
		LEFT JOIN users u ON s.mentor_id = u.id
		LEFT JOIN session_series ss ON ss.id = s.series_id
		LEFT JOIN users eu ON eu.id = s.ended_by
		LEFT JOIN (
			SELECT session_id,
				COUNT(*) as total_fellows,
				COUNT(*) FILTER (WHERE status = 'present') as present_count,
				COUNT(*) FILTER (WHERE status = 'late') as late_count,
				COUNT(*) FILTER (WHERE status = 'absent') as absent_count,
				COUNT(*) FILTER (WHERE status = 'excused') as excused_count,
				COUNT(*) FILTER (WHERE status = 'pending_validation') as pending_count
			FROM session_attendances
			GROUP BY session_id
		) att_stats ON s.id = att_stats.session_id
		LEFT JOIN session_attendances fa ON s.id = fa.session_id AND fa.applicant_id = $3
		WHERE s.program_id = $1
			AND ($2::uuid IS NULL OR s.track_id IS NULL OR s.track_id = $2::uuid)
			AND (
				$3::uuid IS NULL
				OR (
					jsonb_array_length(COALESCE(s.target_applicant_ids, '[]'::jsonb)) = 0
					OR s.target_applicant_ids @> to_jsonb($3::text)
				)
			)
		ORDER BY s.start_time ASC
	`
	rows, err := r.pool.Query(ctx, query, programID, trackID, fellowApplicantID)
	if err != nil {
		return nil, fmt.Errorf("session_repo: list by program: %w", err)
	}
	defer rows.Close()

	var list []model.ProgramSession
	for rows.Next() {
		var s model.ProgramSession
		var rawTargets []byte
		var faID *uuid.UUID
		var faStatus *string
		var faCheckedInAt *time.Time
		var faMarkedBy *uuid.UUID
		var faNotes string
		var faProofImageURL string

		if err := rows.Scan(
			&s.ID, &s.ProgramID, &s.TrackID, &s.TrackName, &s.Title, &s.Description, &s.SessionType,
			&s.StartTime, &s.EndTime, &s.MeetingURL, &s.RecordingURL, &s.MentorID, &s.MentorName,
			&rawTargets,
			&s.GoogleCalendarEventID, &s.GoogleCalendarHTMLLink,
			&s.CreatedAt, &s.UpdatedAt,
			&s.TotalFellows, &s.PresentCount, &s.LateCount, &s.AbsentCount, &s.ExcusedCount, &s.PendingCount,
			&faID, &faStatus, &faCheckedInAt, &faMarkedBy, &faNotes, &faProofImageURL,
			&s.SeriesID, &s.RecurrenceRule, &s.RecurrenceTimezone,
			&s.EndedAt, &s.EndedByName,
		); err != nil {
			return nil, fmt.Errorf("session_repo: scan list by program: %w", err)
		}

		if len(rawTargets) > 0 {
			_ = json.Unmarshal(rawTargets, &s.TargetApplicantIDs)
		}
		if s.TargetApplicantIDs == nil {
			s.TargetApplicantIDs = []uuid.UUID{}
		}

		if s.TotalFellows > 0 {
			s.AttendanceRate = int(math.Round(float64(s.PresentCount+s.LateCount) / float64(s.TotalFellows) * 100))
		}
		describeRecurrence(&s)

		if faID != nil && faStatus != nil && fellowApplicantID != nil {
			s.FellowAttendance = &model.SessionAttendance{
				ID:            *faID,
				SessionID:     s.ID,
				ApplicantID:   *fellowApplicantID,
				Status:        model.AttendanceStatus(*faStatus),
				CheckedInAt:   faCheckedInAt,
				MarkedBy:      faMarkedBy,
				Notes:         faNotes,
				ProofImageURL: faProofImageURL,
			}
		}

		list = append(list, s)
	}
	return list, rows.Err()
}

func (r *SessionRepository) UpdateSession(ctx context.Context, s *model.ProgramSession) (*model.ProgramSession, error) {
	s.UpdatedAt = time.Now()
	if s.TargetApplicantIDs == nil {
		s.TargetApplicantIDs = []uuid.UUID{}
	}

	if r.pool == nil {
		r.mu.Lock()
		defer r.mu.Unlock()
		existing, ok := r.memSessions[s.ID]
		if !ok {
			return nil, ErrSessionNotFound
		}
		existing.Title = s.Title
		existing.Description = s.Description
		existing.SessionType = s.SessionType
		existing.StartTime = s.StartTime
		existing.EndTime = s.EndTime
		existing.MeetingURL = s.MeetingURL
		existing.RecordingURL = s.RecordingURL
		existing.MentorID = s.MentorID
		existing.TrackID = s.TrackID
		existing.TargetApplicantIDs = s.TargetApplicantIDs
		existing.SeriesID = s.SeriesID
		existing.GoogleCalendarHTMLLink = s.GoogleCalendarHTMLLink
		existing.UpdatedAt = s.UpdatedAt
		cp := *existing
		r.fillMemSeries(&cp)
		return &cp, nil
	}

	rawTargets, _ := json.Marshal(s.TargetApplicantIDs)
	if len(rawTargets) == 0 {
		rawTargets = []byte("[]")
	}

	query := `
		UPDATE program_sessions
		SET title = $2, description = $3, session_type = $4, start_time = $5, end_time = $6,
			meeting_url = $7, recording_url = $8, mentor_id = $9, track_id = $10,
			target_applicant_ids = $11, google_calendar_event_id = $12, google_calendar_html_link = $13,
			series_id = $14, google_calendar_host = COALESCE(NULLIF($15, ''), google_calendar_host), updated_at = now()
		WHERE id = $1
		RETURNING id, program_id, track_id, title, description, session_type,
			start_time, end_time, meeting_url, recording_url, mentor_id,
			target_applicant_ids, COALESCE(google_calendar_event_id, ''), COALESCE(google_calendar_html_link, ''),
			created_at, updated_at, series_id, google_calendar_host
	`
	var res model.ProgramSession
	var resRawTargets []byte
	err := r.pool.QueryRow(ctx, query,
		s.ID, s.Title, s.Description, string(s.SessionType), s.StartTime, s.EndTime,
		s.MeetingURL, s.RecordingURL, s.MentorID, s.TrackID,
		rawTargets, s.GoogleCalendarEventID, s.GoogleCalendarHTMLLink, s.SeriesID, s.GoogleCalendarHost,
	).Scan(
		&res.ID, &res.ProgramID, &res.TrackID, &res.Title, &res.Description, &res.SessionType,
		&res.StartTime, &res.EndTime, &res.MeetingURL, &res.RecordingURL, &res.MentorID,
		&resRawTargets, &res.GoogleCalendarEventID, &res.GoogleCalendarHTMLLink,
		&res.CreatedAt, &res.UpdatedAt, &res.SeriesID, &res.GoogleCalendarHost,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrSessionNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("session_repo: update session: %w", err)
	}
	if len(resRawTargets) > 0 {
		_ = json.Unmarshal(resRawTargets, &res.TargetApplicantIDs)
	}
	if res.TargetApplicantIDs == nil {
		res.TargetApplicantIDs = []uuid.UUID{}
	}
	return &res, nil
}

func (r *SessionRepository) DeleteSession(ctx context.Context, id uuid.UUID) error {
	if r.pool == nil {
		r.mu.Lock()
		defer r.mu.Unlock()
		if _, ok := r.memSessions[id]; !ok {
			return ErrSessionNotFound
		}
		delete(r.memSessions, id)
		return nil
	}

	tag, err := r.pool.Exec(ctx, "DELETE FROM program_sessions WHERE id = $1", id)
	if err != nil {
		return fmt.Errorf("session_repo: delete session: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrSessionNotFound
	}
	return nil
}

func (r *SessionRepository) GetSessionAttendanceList(ctx context.Context, sessionID uuid.UUID) ([]model.SessionAttendance, error) {
	session, err := r.GetSessionByID(ctx, sessionID)
	if err != nil {
		return nil, err
	}

	if r.pool == nil {
		r.mu.RLock()
		defer r.mu.RUnlock()
		var list []model.SessionAttendance
		if r.appRepo != nil {
			fellows, _ := r.appRepo.ListByProgram(ctx, session.ProgramID, string(model.StageApprovedForLive))
			for _, f := range fellows {
				if session.TrackID != nil && f.TrackID != nil && *session.TrackID != *f.TrackID {
					continue
				}
				if len(session.TargetApplicantIDs) > 0 {
					targeted := false
					for _, tid := range session.TargetApplicantIDs {
						if tid == f.ID {
							targeted = true
							break
						}
					}
					if !targeted {
						continue
					}
				}
				key := fmt.Sprintf("%s:%s", sessionID, f.ID)
				att, exists := r.memAttendances[key]
				if exists {
					item := *att
					item.FellowName = f.FullName
					item.FellowEmail = f.Email
					list = append(list, item)
				} else {
					list = append(list, model.SessionAttendance{
						ID:          uuid.New(),
						SessionID:   sessionID,
						ApplicantID: f.ID,
						Status:      model.AttendanceStatusAbsent,
						FellowName:  f.FullName,
						FellowEmail: f.Email,
					})
				}
			}
		}
		return list, nil
	}

	query := `
		SELECT
			a.id as applicant_id,
			a.full_name as fellow_name,
			a.email as fellow_email,
			COALESCE(t.name, '') as track_name,
			COALESCE(att.id, gen_random_uuid()) as attendance_id,
			COALESCE(att.status, 'absent') as status,
			att.checked_in_at,
			att.marked_by,
			COALESCE(att.notes, '') as notes,
			COALESCE(att.proof_image_url, '') as proof_image_url,
			COALESCE(att.created_at, now()) as created_at,
			COALESCE(att.updated_at, now()) as updated_at
		FROM applicants a
		LEFT JOIN program_tracks t ON a.track_id = t.id
		LEFT JOIN session_attendances att ON att.session_id = $1 AND att.applicant_id = a.id
		WHERE a.program_id = $2
			AND a.current_stage = 'approved_for_live'
			AND a.deleted_at IS NULL
			AND ($3::uuid IS NULL OR a.track_id IS NULL OR a.track_id = $3::uuid)
			AND ($4::uuid[] IS NULL OR cardinality($4::uuid[]) = 0 OR a.id = ANY($4::uuid[]))
		ORDER BY a.full_name ASC
	`
	rows, err := r.pool.Query(ctx, query, sessionID, session.ProgramID, session.TrackID, session.TargetApplicantIDs)
	if err != nil {
		return nil, fmt.Errorf("session_repo: get attendance list: %w", err)
	}
	defer rows.Close()

	var list []model.SessionAttendance
	for rows.Next() {
		var item model.SessionAttendance
		item.SessionID = sessionID
		var statusStr string
		if err := rows.Scan(
			&item.ApplicantID, &item.FellowName, &item.FellowEmail, &item.TrackName,
			&item.ID, &statusStr, &item.CheckedInAt, &item.MarkedBy, &item.Notes, &item.ProofImageURL,
			&item.CreatedAt, &item.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("session_repo: scan attendance list: %w", err)
		}
		item.Status = model.AttendanceStatus(statusStr)
		list = append(list, item)
	}
	return list, rows.Err()
}

func (r *SessionRepository) BatchUpdateAttendance(ctx context.Context, sessionID uuid.UUID, attendances []model.SessionAttendance, markedBy uuid.UUID) error {
	if r.pool == nil {
		r.mu.Lock()
		defer r.mu.Unlock()
		now := time.Now()
		for _, a := range attendances {
			key := fmt.Sprintf("%s:%s", sessionID, a.ApplicantID)
			existing, ok := r.memAttendances[key]
			if ok {
				existing.Status = a.Status
				existing.Notes = a.Notes
				existing.MarkedBy = &markedBy
				existing.UpdatedAt = now
				if a.Status == model.AttendanceStatusPresent && existing.CheckedInAt == nil {
					existing.CheckedInAt = &now
				}
			} else {
				a.ID = uuid.New()
				a.SessionID = sessionID
				a.MarkedBy = &markedBy
				a.CreatedAt = now
				a.UpdatedAt = now
				if a.Status == model.AttendanceStatusPresent {
					a.CheckedInAt = &now
				}
				cp := a
				r.memAttendances[key] = &cp
			}
		}
		return nil
	}

	query := `
		INSERT INTO session_attendances (
			session_id, applicant_id, status, marked_by, notes, updated_at
		) VALUES ($1, $2, $3, $4, $5, now())
		ON CONFLICT (session_id, applicant_id)
		DO UPDATE SET
			status = EXCLUDED.status,
			marked_by = EXCLUDED.marked_by,
			notes = EXCLUDED.notes,
			updated_at = now()
	`
	for _, a := range attendances {
		if _, err := r.pool.Exec(ctx, query, sessionID, a.ApplicantID, string(a.Status), markedBy, a.Notes); err != nil {
			return fmt.Errorf("session_repo: batch update attendance: %w", err)
		}
	}
	return nil
}

func (r *SessionRepository) FellowCheckIn(ctx context.Context, sessionID uuid.UUID, applicantID uuid.UUID, proofImageURL string, notes string) (*model.SessionAttendance, error) {
	_, err := r.GetSessionByID(ctx, sessionID)
	if err != nil {
		return nil, err
	}

	now := time.Now()
	// Candidate submits proof of attendance; enters pending_validation awaiting mentor review
	status := model.AttendanceStatusPendingValidation

	if r.pool == nil {
		r.mu.Lock()
		defer r.mu.Unlock()
		key := fmt.Sprintf("%s:%s", sessionID, applicantID)
		existing, ok := r.memAttendances[key]
		if ok {
			existing.Status = status
			if existing.CheckedInAt == nil {
				existing.CheckedInAt = &now
			}
			if proofImageURL != "" {
				existing.ProofImageURL = proofImageURL
			}
			if notes != "" {
				existing.Notes = notes
			}
			existing.UpdatedAt = now
			cp := *existing
			return &cp, nil
		}
		newAtt := &model.SessionAttendance{
			ID:            uuid.New(),
			SessionID:     sessionID,
			ApplicantID:   applicantID,
			Status:        status,
			CheckedInAt:   &now,
			ProofImageURL: proofImageURL,
			Notes:         notes,
			CreatedAt:     now,
			UpdatedAt:     now,
		}
		r.memAttendances[key] = newAtt
		cp := *newAtt
		return &cp, nil
	}

	query := `
		INSERT INTO session_attendances (
			session_id, applicant_id, status, checked_in_at, proof_image_url, notes, updated_at
		) VALUES ($1, $2, $3, $4, $5, $6, now())
		ON CONFLICT (session_id, applicant_id)
		DO UPDATE SET
			status = CASE WHEN session_attendances.status = 'excused' THEN 'excused' ELSE EXCLUDED.status END,
			checked_in_at = COALESCE(session_attendances.checked_in_at, EXCLUDED.checked_in_at),
			proof_image_url = CASE WHEN EXCLUDED.proof_image_url <> '' THEN EXCLUDED.proof_image_url ELSE session_attendances.proof_image_url END,
			notes = CASE WHEN EXCLUDED.notes <> '' THEN EXCLUDED.notes ELSE session_attendances.notes END,
			updated_at = now()
		RETURNING id, session_id, applicant_id, status, checked_in_at, marked_by, notes, COALESCE(proof_image_url, ''), created_at, updated_at
	`
	var res model.SessionAttendance
	var statusStr string
	err = r.pool.QueryRow(ctx, query, sessionID, applicantID, string(status), now, proofImageURL, notes).Scan(
		&res.ID, &res.SessionID, &res.ApplicantID, &statusStr, &res.CheckedInAt, &res.MarkedBy, &res.Notes, &res.ProofImageURL, &res.CreatedAt, &res.UpdatedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("session_repo: fellow check in: %w", err)
	}
	res.Status = model.AttendanceStatus(statusStr)
	return &res, nil
}

func (r *SessionRepository) ValidateAttendance(ctx context.Context, sessionID uuid.UUID, applicantID uuid.UUID, status model.AttendanceStatus, notes string, markedBy uuid.UUID) (*model.SessionAttendance, error) {
	now := time.Now()
	if r.pool == nil {
		r.mu.Lock()
		defer r.mu.Unlock()
		key := fmt.Sprintf("%s:%s", sessionID, applicantID)
		existing, ok := r.memAttendances[key]
		if ok {
			existing.Status = status
			existing.MarkedBy = &markedBy
			if notes != "" {
				existing.Notes = notes
			}
			existing.UpdatedAt = now
			if (status == model.AttendanceStatusPresent || status == model.AttendanceStatusLate) && existing.CheckedInAt == nil {
				existing.CheckedInAt = &now
			}
			cp := *existing
			return &cp, nil
		}
		newAtt := &model.SessionAttendance{
			ID:          uuid.New(),
			SessionID:   sessionID,
			ApplicantID: applicantID,
			Status:      status,
			MarkedBy:    &markedBy,
			Notes:       notes,
			CreatedAt:   now,
			UpdatedAt:   now,
		}
		if status == model.AttendanceStatusPresent || status == model.AttendanceStatusLate {
			newAtt.CheckedInAt = &now
		}
		r.memAttendances[key] = newAtt
		cp := *newAtt
		return &cp, nil
	}

	query := `
		INSERT INTO session_attendances (
			session_id, applicant_id, status, marked_by, notes, updated_at
		) VALUES ($1, $2, $3, $4, $5, now())
		ON CONFLICT (session_id, applicant_id)
		DO UPDATE SET
			status = EXCLUDED.status,
			marked_by = EXCLUDED.marked_by,
			notes = CASE WHEN EXCLUDED.notes <> '' THEN EXCLUDED.notes ELSE session_attendances.notes END,
			updated_at = now()
		RETURNING id, session_id, applicant_id, status, checked_in_at, marked_by, notes, COALESCE(proof_image_url, ''), created_at, updated_at
	`
	var res model.SessionAttendance
	var statusStr string
	err := r.pool.QueryRow(ctx, query, sessionID, applicantID, string(status), markedBy, notes).Scan(
		&res.ID, &res.SessionID, &res.ApplicantID, &statusStr, &res.CheckedInAt, &res.MarkedBy, &res.Notes, &res.ProofImageURL, &res.CreatedAt, &res.UpdatedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("session_repo: validate attendance: %w", err)
	}
	res.Status = model.AttendanceStatus(statusStr)
	return &res, nil
}

func (r *SessionRepository) GetFellowAttendanceSummary(ctx context.Context, programID uuid.UUID) ([]model.FellowAttendanceSummary, error) {
	if r.pool == nil {
		r.mu.RLock()
		defer r.mu.RUnlock()
		var summaries []model.FellowAttendanceSummary
		if r.appRepo != nil {
			fellows, _ := r.appRepo.ListByProgram(ctx, programID, string(model.StageApprovedForLive))

			for _, f := range fellows {
				totalSessions := 0
				for _, s := range r.memSessions {
					if s.ProgramID == programID {
						if s.TrackID != nil && f.TrackID != nil && *s.TrackID != *f.TrackID {
							continue
						}
						if len(s.TargetApplicantIDs) > 0 {
							targeted := false
							for _, tid := range s.TargetApplicantIDs {
								if tid == f.ID {
									targeted = true
									break
								}
							}
							if !targeted {
								continue
							}
						}
						totalSessions++
					}
				}

				present := 0
				late := 0
				absent := 0
				excused := 0
				pending := 0
				for _, att := range r.memAttendances {
					if att.ApplicantID == f.ID {
						switch att.Status {
						case model.AttendanceStatusPresent:
							present++
						case model.AttendanceStatusLate:
							late++
						case model.AttendanceStatusAbsent:
							absent++
						case model.AttendanceStatusExcused:
							excused++
						case model.AttendanceStatusPendingValidation:
							pending++
						}
					}
				}
				rate := 0
				if totalSessions > 0 {
					rate = int(math.Round(float64(present+late) / float64(totalSessions) * 100))
				}
				statusLabel := "Good"
				if rate < 65 {
					statusLabel = "At Risk"
				} else if rate < 80 {
					statusLabel = "Warning"
				}

				summaries = append(summaries, model.FellowAttendanceSummary{
					ApplicantID:    f.ID,
					FullName:       f.FullName,
					Email:          f.Email,
					TotalSessions:  totalSessions,
					PresentCount:   present,
					LateCount:      late,
					AbsentCount:    absent,
					ExcusedCount:   excused,
					PendingCount:   pending,
					AttendanceRate: rate,
					Status:         statusLabel,
				})
			}
		}
		return summaries, nil
	}

	query := `
		WITH prog_sessions AS (
			SELECT id, track_id, COALESCE(target_applicant_ids, '[]'::jsonb) as target_applicant_ids
			FROM program_sessions
			WHERE program_id = $1
		),
		accepted_fellows AS (
			SELECT a.id, a.full_name, a.email, a.track_id, COALESCE(t.name, '') as track_name
			FROM applicants a
			LEFT JOIN program_tracks t ON a.track_id = t.id
			WHERE a.program_id = $1
				AND a.current_stage = 'approved_for_live'
				AND a.deleted_at IS NULL
		)
		SELECT
			f.id,
			f.full_name,
			f.email,
			f.track_name,
			(SELECT COUNT(*) FROM prog_sessions ps 
			 WHERE (ps.track_id IS NULL OR ps.track_id = f.track_id)
			   AND (jsonb_array_length(ps.target_applicant_ids) = 0 OR ps.target_applicant_ids @> to_jsonb(f.id::text))
			) as total_sessions,
			COUNT(att.id) FILTER (WHERE att.status = 'present') as present_count,
			COUNT(att.id) FILTER (WHERE att.status = 'late') as late_count,
			COUNT(att.id) FILTER (WHERE att.status = 'absent') as absent_count,
			COUNT(att.id) FILTER (WHERE att.status = 'excused') as excused_count,
			COUNT(att.id) FILTER (WHERE att.status = 'pending_validation') as pending_count
		FROM accepted_fellows f
		LEFT JOIN session_attendances att ON att.applicant_id = f.id
		GROUP BY f.id, f.full_name, f.email, f.track_id, f.track_name
		ORDER BY f.full_name ASC
	`
	rows, err := r.pool.Query(ctx, query, programID)
	if err != nil {
		return nil, fmt.Errorf("session_repo: attendance summary: %w", err)
	}
	defer rows.Close()

	var summaries []model.FellowAttendanceSummary
	for rows.Next() {
		var s model.FellowAttendanceSummary
		if err := rows.Scan(
			&s.ApplicantID, &s.FullName, &s.Email, &s.TrackName,
			&s.TotalSessions, &s.PresentCount, &s.LateCount, &s.AbsentCount, &s.ExcusedCount, &s.PendingCount,
		); err != nil {
			return nil, fmt.Errorf("session_repo: scan summary: %w", err)
		}
		if s.TotalSessions > 0 {
			s.AttendanceRate = int(math.Round(float64(s.PresentCount+s.LateCount) / float64(s.TotalSessions) * 100))
		}
		if s.AttendanceRate >= 80 {
			s.Status = "Good"
		} else if s.AttendanceRate >= 65 {
			s.Status = "Warning"
		} else {
			s.Status = "At Risk"
		}
		summaries = append(summaries, s)
	}
	return summaries, rows.Err()
}

// GetSessionInvitedAttendees resolves the list of fellows and mentors who are invited to a session.
func (r *SessionRepository) GetSessionInvitedAttendees(
	ctx context.Context,
	programID uuid.UUID,
	trackID *uuid.UUID,
	targetApplicantIDs []uuid.UUID,
	mentorID *uuid.UUID,
) ([]calendar.Attendee, error) {
	var attendees []calendar.Attendee

	if r.pool == nil {
		r.mu.RLock()
		defer r.mu.RUnlock()
		for _, id := range targetApplicantIDs {
			attendees = append(attendees, calendar.Attendee{
				ID:    id,
				Name:  "Fellow " + id.String()[:6],
				Email: fmt.Sprintf("fellow-%s@example.com", id.String()[:6]),
				Role:  "fellow",
			})
		}
		if mentorID != nil {
			attendees = append(attendees, calendar.Attendee{
				ID:    *mentorID,
				Name:  "Assigned Mentor",
				Email: "mentor@example.com",
				Role:  "mentor",
			})
		}
		return attendees, nil
	}

	query := `
		SELECT a.id, a.full_name, a.email, COALESCE(t.name, '')
		FROM applicants a
		LEFT JOIN program_tracks t ON a.track_id = t.id
		WHERE a.program_id = $1
			AND a.current_stage = 'approved_for_live'
			AND a.deleted_at IS NULL
			AND ($2::uuid IS NULL OR a.track_id IS NULL OR a.track_id = $2::uuid)
			AND ($3::uuid[] IS NULL OR cardinality($3::uuid[]) = 0 OR a.id = ANY($3::uuid[]))
		ORDER BY a.full_name ASC
	`
	rows, err := r.pool.Query(ctx, query, programID, trackID, targetApplicantIDs)
	if err != nil {
		return nil, fmt.Errorf("session_repo: get session invited attendees: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var att calendar.Attendee
		att.Role = "fellow"
		if err := rows.Scan(&att.ID, &att.Name, &att.Email, &att.TrackName); err != nil {
			return nil, fmt.Errorf("session_repo: scan attendee: %w", err)
		}
		attendees = append(attendees, att)
	}

	if mentorID != nil {
		var mentorAtt calendar.Attendee
		mentorAtt.Role = "mentor"
		mentorQuery := `SELECT id, name, email FROM users WHERE id = $1`
		err := r.pool.QueryRow(ctx, mentorQuery, *mentorID).Scan(&mentorAtt.ID, &mentorAtt.Name, &mentorAtt.Email)
		if err == nil && mentorAtt.Email != "" {
			attendees = append(attendees, mentorAtt)
		}
	}

	return attendees, nil
}

func (r *SessionRepository) UpdateWorkspaceState(ctx context.Context, sessionID uuid.UUID, state json.RawMessage) error {
	if r.pool == nil {
		r.mu.Lock()
		defer r.mu.Unlock()
		if s, ok := r.memSessions[sessionID]; ok {
			s.WorkspaceState = state
			s.UpdatedAt = time.Now()
			return nil
		}
		return ErrSessionNotFound
	}

	query := `
		UPDATE program_sessions
		SET workspace_state = $2, updated_at = now()
		WHERE id = $1
	`
	tag, err := r.pool.Exec(ctx, query, sessionID, state)
	if err != nil {
		return fmt.Errorf("session_repo: update workspace state: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrSessionNotFound
	}
	return nil
}

func (r *SessionRepository) GetWorkspaceState(ctx context.Context, sessionID uuid.UUID) (json.RawMessage, error) {
	if r.pool == nil {
		r.mu.RLock()
		defer r.mu.RUnlock()
		if s, ok := r.memSessions[sessionID]; ok {
			if len(s.WorkspaceState) == 0 {
				return json.RawMessage("{}"), nil
			}
			return s.WorkspaceState, nil
		}
		return nil, ErrSessionNotFound
	}

	query := `
		SELECT COALESCE(workspace_state, '{}'::jsonb)
		FROM program_sessions
		WHERE id = $1
	`
	var raw []byte
	err := r.pool.QueryRow(ctx, query, sessionID).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrSessionNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("session_repo: get workspace state: %w", err)
	}
	if len(raw) == 0 {
		return json.RawMessage("{}"), nil
	}
	return json.RawMessage(raw), nil
}


// ListMentorAttendance returns the recorded mentor attendance for a program's sessions.
// Pass a session ID to limit it to one session.
func (r *SessionRepository) ListMentorAttendance(ctx context.Context, programID uuid.UUID, sessionID *uuid.UUID) ([]model.MentorAttendance, error) {
	if r.pool == nil {
		r.mu.RLock()
		defer r.mu.RUnlock()
		var list []model.MentorAttendance
		for _, att := range r.memMentorAtt {
			sess, ok := r.memSessions[att.SessionID]
			if !ok || sess.ProgramID != programID {
				continue
			}
			if sessionID != nil && att.SessionID != *sessionID {
				continue
			}
			list = append(list, *att)
		}
		return list, nil
	}

	query := `
		SELECT ma.session_id, ma.user_id, ma.status, ma.notes, ma.marked_by, ma.updated_at
		FROM session_mentor_attendances ma
		JOIN program_sessions ps ON ps.id = ma.session_id
		WHERE ps.program_id = $1 AND ($2::uuid IS NULL OR ma.session_id = $2::uuid)
	`
	rows, err := r.pool.Query(ctx, query, programID, sessionID)
	if err != nil {
		return nil, fmt.Errorf("session_repo: list mentor attendance: %w", err)
	}
	defer rows.Close()

	var list []model.MentorAttendance
	for rows.Next() {
		var a model.MentorAttendance
		var updatedAt time.Time
		if err := rows.Scan(&a.SessionID, &a.UserID, &a.Status, &a.Notes, &a.MarkedBy, &updatedAt); err != nil {
			return nil, fmt.Errorf("session_repo: scan mentor attendance: %w", err)
		}
		a.UpdatedAt = &updatedAt
		a.Recorded = true
		list = append(list, a)
	}
	return list, rows.Err()
}

// BatchUpdateMentorAttendance records or updates mentor attendance for one session.
func (r *SessionRepository) BatchUpdateMentorAttendance(ctx context.Context, sessionID uuid.UUID, attendances []model.MentorAttendance, markedBy uuid.UUID) error {
	if r.pool == nil {
		r.mu.Lock()
		defer r.mu.Unlock()
		now := time.Now()
		for _, a := range attendances {
			rec := model.MentorAttendance{
				SessionID: sessionID,
				UserID:    a.UserID,
				Status:    a.Status,
				Notes:     a.Notes,
				MarkedBy:  &markedBy,
				UpdatedAt: &now,
				Recorded:  true,
			}
			r.memMentorAtt[fmt.Sprintf("%s:%s", sessionID, a.UserID)] = &rec
		}
		return nil
	}

	query := `
		INSERT INTO session_mentor_attendances (session_id, user_id, status, notes, marked_by, updated_at)
		VALUES ($1, $2, $3, $4, $5, now())
		ON CONFLICT (session_id, user_id)
		DO UPDATE SET
			status = EXCLUDED.status,
			notes = EXCLUDED.notes,
			marked_by = EXCLUDED.marked_by,
			updated_at = now()
	`
	for _, a := range attendances {
		if _, err := r.pool.Exec(ctx, query, sessionID, a.UserID, string(a.Status), a.Notes, markedBy); err != nil {
			return fmt.Errorf("session_repo: batch update mentor attendance: %w", err)
		}
	}
	return nil
}

// SetSessionEnded marks a session as ended (endedAt set) or open again (endedAt nil).
func (r *SessionRepository) SetSessionEnded(ctx context.Context, id uuid.UUID, endedAt *time.Time, by *uuid.UUID, byName string) error {
	if r.pool == nil {
		r.mu.Lock()
		defer r.mu.Unlock()
		s, ok := r.memSessions[id]
		if !ok {
			return ErrSessionNotFound
		}
		s.EndedAt = endedAt
		s.EndedByName = ""
		if endedAt != nil {
			s.EndedByName = byName
		}
		return nil
	}
	if endedAt == nil {
		by = nil
	}
	tag, err := r.pool.Exec(ctx, `UPDATE program_sessions SET ended_at = $2, ended_by = $3, updated_at = now() WHERE id = $1`, id, endedAt, by)
	if err != nil {
		return fmt.Errorf("session_repo: set ended: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrSessionNotFound
	}
	return nil
}

// ListSessionsAwaitingRecording returns the sessions held in a Google Meet room that ended in
// (from, to] and have no recording link yet, oldest first.
func (r *SessionRepository) ListSessionsAwaitingRecording(ctx context.Context, from, to time.Time) ([]uuid.UUID, error) {
	if r.pool == nil {
		r.mu.RLock()
		defer r.mu.RUnlock()
		var ids []uuid.UUID
		for _, s := range r.memSessions {
			if s.RecordingURL == "" && strings.HasPrefix(s.MeetingURL, "https://meet.google.com/") &&
				s.EndTime.After(from) && !s.EndTime.After(to) {
				ids = append(ids, s.ID)
			}
		}
		return ids, nil
	}
	rows, err := r.pool.Query(ctx, `
		SELECT id FROM program_sessions
		WHERE recording_url = '' AND meeting_url LIKE 'https://meet.google.com/%'
			AND end_time > $1 AND end_time <= $2
		ORDER BY end_time`, from, to)
	if err != nil {
		return nil, fmt.Errorf("session_repo: list sessions awaiting recording: %w", err)
	}
	defer rows.Close()
	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("session_repo: scan session awaiting recording: %w", err)
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// SetRecordingURL saves a recording link on a session that has none yet, so a link someone typed in
// is never replaced. It reports whether the link was saved.
func (r *SessionRepository) SetRecordingURL(ctx context.Context, id uuid.UUID, recordingURL string) (bool, error) {
	if r.pool == nil {
		r.mu.Lock()
		defer r.mu.Unlock()
		s, ok := r.memSessions[id]
		if !ok || s.RecordingURL != "" {
			return false, nil
		}
		s.RecordingURL = recordingURL
		return true, nil
	}
	tag, err := r.pool.Exec(ctx,
		`UPDATE program_sessions SET recording_url = $2, updated_at = now() WHERE id = $1 AND recording_url = ''`,
		id, recordingURL)
	if err != nil {
		return false, fmt.Errorf("session_repo: set recording url: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}

// RecordingOpenByLink is a session recording FellowHire once opened to anyone with the link.
type RecordingOpenByLink struct {
	SessionID    uuid.UUID
	Host         string // the Google account that owns the recording ("" = the default account)
	SharedURL    string // the recording link that was opened
	RecordingURL string // the session's recording link now (an admin may have changed it since)
}

// ListRecordingsOpenByLink returns the sessions whose recording FellowHire opened to anyone with the
// link and hasn't closed again, oldest first.
func (r *SessionRepository) ListRecordingsOpenByLink(ctx context.Context) ([]RecordingOpenByLink, error) {
	if r.pool == nil {
		r.mu.RLock()
		defer r.mu.RUnlock()
		var out []RecordingOpenByLink
		for _, s := range r.memSessions {
			if shared := r.memSharedURL[s.ID]; shared != "" {
				out = append(out, RecordingOpenByLink{SessionID: s.ID, Host: s.GoogleCalendarHost, SharedURL: shared, RecordingURL: s.RecordingURL})
			}
		}
		return out, nil
	}
	rows, err := r.pool.Query(ctx, `
		SELECT id, google_calendar_host, recording_shared_url, recording_url FROM program_sessions
		WHERE recording_shared_url <> ''
		ORDER BY end_time`)
	if err != nil {
		return nil, fmt.Errorf("session_repo: list recordings open by link: %w", err)
	}
	defer rows.Close()
	var out []RecordingOpenByLink
	for rows.Next() {
		var rec RecordingOpenByLink
		if err := rows.Scan(&rec.SessionID, &rec.Host, &rec.SharedURL, &rec.RecordingURL); err != nil {
			return nil, fmt.Errorf("session_repo: scan recording open by link: %w", err)
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

// SetRecordingSharedByLink notes which recording link of the session is open to anyone with the link;
// "" means none is.
func (r *SessionRepository) SetRecordingSharedByLink(ctx context.Context, id uuid.UUID, recordingURL string) error {
	if r.pool == nil {
		r.mu.Lock()
		defer r.mu.Unlock()
		if recordingURL == "" {
			delete(r.memSharedURL, id)
		} else {
			r.memSharedURL[id] = recordingURL
		}
		return nil
	}
	if _, err := r.pool.Exec(ctx,
		`UPDATE program_sessions SET recording_shared_url = $2 WHERE id = $1`, id, recordingURL); err != nil {
		return fmt.Errorf("session_repo: set recording shared by link: %w", err)
	}
	return nil
}
