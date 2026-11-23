package repository

import (
	"context"
	"fmt"
	"math"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Workspace activity kinds recorded from the live workspace.
const (
	WorkspaceActivityJoin    = "join"     // someone opened the session's workspace
	WorkspaceActivityCodeRun = "code_run" // someone ran a code file
)

// WorkspaceActivity is one recorded workspace event.
type WorkspaceActivity struct {
	SessionID uuid.UUID
	ProgramID uuid.UUID
	UserID    uuid.UUID
	Role      string
	Kind      string
	Language  string
	OK        bool
}

// AnalyticsRepository records workspace activity and sums up each program section for the
// admin and mentor analytics view.
type AnalyticsRepository struct {
	pool *pgxpool.Pool

	mu  sync.Mutex
	mem []WorkspaceActivity // used when there is no database (tests)
}

func NewAnalyticsRepository(pool *pgxpool.Pool) *AnalyticsRepository {
	return &AnalyticsRepository{pool: pool}
}

// RecordWorkspaceActivity stores one workspace event.
func (r *AnalyticsRepository) RecordWorkspaceActivity(ctx context.Context, a WorkspaceActivity) error {
	if r.pool == nil {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.mem = append(r.mem, a)
		return nil
	}
	_, err := r.pool.Exec(ctx, `
		INSERT INTO workspace_activity (session_id, program_id, user_id, role, kind, language, ok)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
	`, a.SessionID, a.ProgramID, a.UserID, a.Role, a.Kind, a.Language, a.OK)
	if err != nil {
		return fmt.Errorf("analytics_repo: record workspace activity: %w", err)
	}
	return nil
}

// RecordedActivity returns what was recorded without a database (for tests).
func (r *AnalyticsRepository) RecordedActivity() []WorkspaceActivity {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]WorkspaceActivity(nil), r.mem...)
}

// ProgramAnalytics is one program's numbers, section by section. Percentages are 0-100 and nil
// when there is nothing to divide by yet.
type ProgramAnalytics struct {
	Fellows      int                  `json:"fellows"`
	Applications ApplicationAnalytics `json:"applications"`
	MCQ          MCQAnalytics         `json:"mcq"`
	AIInterview  AIInterviewAnalytics `json:"ai_interview"`
	Sessions     SessionAnalytics     `json:"sessions"`
	Workspace    WorkspaceAnalytics   `json:"workspace"`
	Assignments  AssignmentAnalytics  `json:"assignments"`
}

type ApplicationAnalytics struct {
	Total   int            `json:"total"`
	ByStage map[string]int `json:"by_stage"`
}

type MCQAnalytics struct {
	Started          int             `json:"started"`
	Completed        int             `json:"completed"`
	Passed           int             `json:"passed"`
	PassRate         *int            `json:"pass_rate"`
	AvgScore         *int            `json:"avg_score"`
	AvgMinutes       *int            `json:"avg_minutes"`
	HardestQuestions []QuestionStats `json:"hardest_questions"`
}

type QuestionStats struct {
	QuestionID  string `json:"question_id"`
	Text        string `json:"text"`
	Answered    int    `json:"answered"`
	CorrectRate int    `json:"correct_rate"`
}

type AIInterviewAnalytics struct {
	Invited        int  `json:"invited"` // every interview sent out, whatever its state now
	Started        int  `json:"started"`
	Completed      int  `json:"completed"`
	Expired        int  `json:"expired"`
	CompletionRate *int `json:"completion_rate"`
	AvgScore       *int `json:"avg_score"`
	Retakes        int  `json:"retakes"`
}

type SessionAnalytics struct {
	Total    int `json:"total"`
	Held     int `json:"held"`
	Upcoming int `json:"upcoming"`
	// Filled in by the handler from the attendance summary
	AvgAttendanceRate *int `json:"avg_attendance_rate"`
	Good              int  `json:"good"`
	Warning           int  `json:"warning"`
	AtRisk            int  `json:"at_risk"`
	// Average 1-5 score fellows gave the mentor and the organizers
	MentorRating      *float64 `json:"mentor_rating"`
	OrganizerRating   *float64 `json:"organizer_rating"`
	FeedbackResponses int      `json:"feedback_responses"`
}

type WorkspaceAnalytics struct {
	SessionsUsed   int                  `json:"sessions_used"`   // sessions whose workspace someone opened
	FellowsJoined  int                  `json:"fellows_joined"`  // fellows who opened any workspace
	CodeRuns       int                  `json:"code_runs"`
	FailedRuns     int                  `json:"failed_runs"`
	FellowsRanCode int                  `json:"fellows_ran_code"`
	ErrorRate      *int                 `json:"error_rate"`
	ByLanguage     []LanguageRuns       `json:"by_language"`
	RecentSessions []SessionWorkspaceUse `json:"recent_sessions"`
}

type LanguageRuns struct {
	Language string `json:"language"`
	Runs     int    `json:"runs"`
}

type SessionWorkspaceUse struct {
	SessionID uuid.UUID `json:"session_id"`
	Title     string    `json:"title"`
	StartTime time.Time `json:"start_time"`
	People    int       `json:"people"`
	CodeRuns  int       `json:"code_runs"`
}

type AssignmentAnalytics struct {
	Published      int  `json:"published"`
	Expected       int  `json:"expected"` // submissions expected: each assignment times the fellows it is for
	Submitted      int  `json:"submitted"`
	Late           int  `json:"late"`
	Graded         int  `json:"graded"`
	SubmissionRate *int `json:"submission_rate"`
	AvgScore       *int `json:"avg_score"` // graded work as a percentage of its max points
}

// fellowFilter matches the program's fellows: admitted, or invited into the program room.
const fellowFilter = `a.deleted_at IS NULL AND (a.current_stage IN ('approved_for_live', 'completed') OR a.program_room_invited_at IS NOT NULL)`

func pct(part, whole int) *int {
	if whole <= 0 {
		return nil
	}
	v := int(math.Round(float64(part) * 100 / float64(whole)))
	return &v
}

func roundPtr(f *float64) *int {
	if f == nil {
		return nil
	}
	v := int(math.Round(*f))
	return &v
}

func round1(f *float64) *float64 {
	if f == nil {
		return nil
	}
	v := math.Round(*f*10) / 10
	return &v
}

// ProgramAnalytics sums up every section of one program.
func (r *AnalyticsRepository) ProgramAnalytics(ctx context.Context, programID uuid.UUID) (*ProgramAnalytics, error) {
	out := &ProgramAnalytics{
		Applications: ApplicationAnalytics{ByStage: map[string]int{}},
		MCQ:          MCQAnalytics{HardestQuestions: []QuestionStats{}},
		Workspace:    WorkspaceAnalytics{ByLanguage: []LanguageRuns{}, RecentSessions: []SessionWorkspaceUse{}},
	}
	if r.pool == nil {
		r.mu.Lock()
		for _, a := range r.mem {
			if a.ProgramID == programID && a.Kind == WorkspaceActivityCodeRun {
				out.Workspace.CodeRuns++
			}
		}
		r.mu.Unlock()
		return out, nil
	}

	steps := []func(context.Context, uuid.UUID, *ProgramAnalytics) error{
		r.applications, r.mcq, r.hardestQuestions, r.aiInterviews, r.sessions, r.feedback,
		r.workspace, r.workspaceLanguages, r.workspaceSessions, r.assignments,
	}
	for _, step := range steps {
		if err := step(ctx, programID, out); err != nil {
			return nil, fmt.Errorf("analytics_repo: %w", err)
		}
	}
	return out, nil
}

func (r *AnalyticsRepository) applications(ctx context.Context, programID uuid.UUID, out *ProgramAnalytics) error {
	rows, err := r.pool.Query(ctx, `
		SELECT current_stage, count(*) FROM applicants
		WHERE program_id = $1 AND deleted_at IS NULL
		GROUP BY current_stage
	`, programID)
	if err != nil {
		return fmt.Errorf("applications: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var stage string
		var n int
		if err := rows.Scan(&stage, &n); err != nil {
			return fmt.Errorf("applications: %w", err)
		}
		out.Applications.ByStage[stage] = n
		out.Applications.Total += n
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("applications: %w", err)
	}
	return r.pool.QueryRow(ctx, `SELECT count(*) FROM applicants a WHERE a.program_id = $1 AND `+fellowFilter, programID).
		Scan(&out.Fellows)
}

func (r *AnalyticsRepository) mcq(ctx context.Context, programID uuid.UUID, out *ProgramAnalytics) error {
	var avgScore, avgSeconds *float64
	err := r.pool.QueryRow(ctx, `
		SELECT count(*),
		       count(*) FILTER (WHERE ts.status = 'completed'),
		       count(*) FILTER (WHERE ts.status = 'completed' AND ts.passed),
		       (avg(ts.total_score) FILTER (WHERE ts.status = 'completed'))::float8,
		       (avg(ts.time_spent_seconds) FILTER (WHERE ts.status = 'completed' AND ts.time_spent_seconds > 0))::float8
		FROM test_submissions ts
		JOIN applicants a ON a.id = ts.applicant_id AND a.deleted_at IS NULL
		WHERE ts.program_id = $1
	`, programID).Scan(&out.MCQ.Started, &out.MCQ.Completed, &out.MCQ.Passed, &avgScore, &avgSeconds)
	if err != nil {
		return fmt.Errorf("mcq: %w", err)
	}
	out.MCQ.PassRate = pct(out.MCQ.Passed, out.MCQ.Completed)
	out.MCQ.AvgScore = roundPtr(avgScore)
	if avgSeconds != nil {
		minutes := *avgSeconds / 60
		out.MCQ.AvgMinutes = roundPtr(&minutes)
	}
	return nil
}

// hardestQuestions lists the questions answered correctly least often (answered at least 3 times).
func (r *AnalyticsRepository) hardestQuestions(ctx context.Context, programID uuid.UUID, out *ProgramAnalytics) error {
	rows, err := r.pool.Query(ctx, `
		WITH answers AS (
			SELECT ans->>'question_id' AS qid, (ans->>'is_correct')::boolean AS correct
			FROM test_submissions ts
			JOIN applicants a ON a.id = ts.applicant_id AND a.deleted_at IS NULL
			CROSS JOIN LATERAL jsonb_array_elements(ts.answers) ans
			WHERE ts.program_id = $1 AND ts.status = 'completed' AND jsonb_typeof(ans->'is_correct') = 'boolean'
		)
		SELECT ans.qid, COALESCE(q.question_text, ''), count(*), count(*) FILTER (WHERE ans.correct)
		FROM answers ans
		LEFT JOIN mcq_questions q ON q.id::text = ans.qid
		GROUP BY ans.qid, q.question_text
		HAVING count(*) >= 3
		ORDER BY count(*) FILTER (WHERE ans.correct)::float / count(*), count(*) DESC
		LIMIT 5
	`, programID)
	if err != nil {
		return fmt.Errorf("hardest questions: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var q QuestionStats
		var correct int
		if err := rows.Scan(&q.QuestionID, &q.Text, &q.Answered, &correct); err != nil {
			return fmt.Errorf("hardest questions: %w", err)
		}
		q.CorrectRate = *pct(correct, q.Answered)
		out.MCQ.HardestQuestions = append(out.MCQ.HardestQuestions, q)
	}
	return rows.Err()
}

func (r *AnalyticsRepository) aiInterviews(ctx context.Context, programID uuid.UUID, out *ProgramAnalytics) error {
	var avgScore *float64
	err := r.pool.QueryRow(ctx, `
		SELECT count(*),
		       count(*) FILTER (WHERE i.started_at IS NOT NULL OR i.status IN ('in_progress', 'completed')),
		       count(*) FILTER (WHERE i.status = 'completed'),
		       count(*) FILTER (WHERE i.status = 'expired'),
		       (avg(i.scorecard_score) FILTER (WHERE i.status = 'completed' AND i.scorecard_score > 0))::float8
		FROM ai_interviews i
		JOIN applicants a ON a.id = i.applicant_id AND a.deleted_at IS NULL
		WHERE i.program_id = $1
	`, programID).Scan(&out.AIInterview.Invited, &out.AIInterview.Started, &out.AIInterview.Completed, &out.AIInterview.Expired, &avgScore)
	if err != nil {
		return fmt.Errorf("ai interviews: %w", err)
	}
	out.AIInterview.CompletionRate = pct(out.AIInterview.Completed, out.AIInterview.Invited)
	out.AIInterview.AvgScore = roundPtr(avgScore)
	err = r.pool.QueryRow(ctx, `
		SELECT count(*) FROM ai_interview_attempts t
		JOIN ai_interviews i ON i.id = t.ai_interview_id
		WHERE i.program_id = $1
	`, programID).Scan(&out.AIInterview.Retakes)
	if err != nil {
		return fmt.Errorf("ai interview retakes: %w", err)
	}
	return nil
}

func (r *AnalyticsRepository) sessions(ctx context.Context, programID uuid.UUID, out *ProgramAnalytics) error {
	err := r.pool.QueryRow(ctx, `
		SELECT count(*),
		       count(*) FILTER (WHERE start_time <= now() OR ended_at IS NOT NULL),
		       count(*) FILTER (WHERE start_time > now() AND ended_at IS NULL)
		FROM program_sessions WHERE program_id = $1
	`, programID).Scan(&out.Sessions.Total, &out.Sessions.Held, &out.Sessions.Upcoming)
	if err != nil {
		return fmt.Errorf("sessions: %w", err)
	}
	return nil
}

func (r *AnalyticsRepository) feedback(ctx context.Context, programID uuid.UUID, out *ProgramAnalytics) error {
	var mentor, organizer *float64
	err := r.pool.QueryRow(ctx, `
		SELECT (avg(s.value::numeric) FILTER (WHERE f.direction = 'to_mentor'))::float8,
		       (avg(s.value::numeric) FILTER (WHERE f.direction = 'fellow_to_organizer'))::float8,
		       count(DISTINCT f.id) FILTER (WHERE f.direction IN ('to_mentor', 'fellow_to_organizer'))
		FROM session_feedback f
		CROSS JOIN LATERAL jsonb_each_text(f.scores) s
		WHERE f.program_id = $1 AND s.value ~ '^[1-5]$'
	`, programID).Scan(&mentor, &organizer, &out.Sessions.FeedbackResponses)
	if err != nil {
		return fmt.Errorf("feedback: %w", err)
	}
	out.Sessions.MentorRating = round1(mentor)
	out.Sessions.OrganizerRating = round1(organizer)
	return nil
}

func (r *AnalyticsRepository) workspace(ctx context.Context, programID uuid.UUID, out *ProgramAnalytics) error {
	w := &out.Workspace
	err := r.pool.QueryRow(ctx, `
		SELECT count(DISTINCT session_id) FILTER (WHERE kind = 'join'),
		       count(DISTINCT user_id) FILTER (WHERE kind = 'join' AND role = 'candidate'),
		       count(*) FILTER (WHERE kind = 'code_run'),
		       count(*) FILTER (WHERE kind = 'code_run' AND NOT ok),
		       count(DISTINCT user_id) FILTER (WHERE kind = 'code_run' AND role = 'candidate')
		FROM workspace_activity WHERE program_id = $1
	`, programID).Scan(&w.SessionsUsed, &w.FellowsJoined, &w.CodeRuns, &w.FailedRuns, &w.FellowsRanCode)
	if err != nil {
		return fmt.Errorf("workspace: %w", err)
	}
	w.ErrorRate = pct(w.FailedRuns, w.CodeRuns)
	return nil
}

func (r *AnalyticsRepository) workspaceLanguages(ctx context.Context, programID uuid.UUID, out *ProgramAnalytics) error {
	rows, err := r.pool.Query(ctx, `
		SELECT language, count(*) FROM workspace_activity
		WHERE program_id = $1 AND kind = 'code_run' AND language <> ''
		GROUP BY language ORDER BY count(*) DESC, language LIMIT 8
	`, programID)
	if err != nil {
		return fmt.Errorf("workspace languages: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var l LanguageRuns
		if err := rows.Scan(&l.Language, &l.Runs); err != nil {
			return fmt.Errorf("workspace languages: %w", err)
		}
		out.Workspace.ByLanguage = append(out.Workspace.ByLanguage, l)
	}
	return rows.Err()
}

// workspaceSessions shows the last eight sessions held: how many people opened the workspace and
// how much code ran.
func (r *AnalyticsRepository) workspaceSessions(ctx context.Context, programID uuid.UUID, out *ProgramAnalytics) error {
	rows, err := r.pool.Query(ctx, `
		SELECT s.id, s.title, s.start_time,
		       count(DISTINCT w.user_id) FILTER (WHERE w.kind = 'join'),
		       count(w.id) FILTER (WHERE w.kind = 'code_run')
		FROM program_sessions s
		LEFT JOIN workspace_activity w ON w.session_id = s.id
		WHERE s.program_id = $1 AND (s.start_time <= now() OR s.ended_at IS NOT NULL)
		GROUP BY s.id, s.title, s.start_time
		ORDER BY s.start_time DESC
		LIMIT 8
	`, programID)
	if err != nil {
		return fmt.Errorf("workspace sessions: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var s SessionWorkspaceUse
		if err := rows.Scan(&s.SessionID, &s.Title, &s.StartTime, &s.People, &s.CodeRuns); err != nil {
			return fmt.Errorf("workspace sessions: %w", err)
		}
		out.Workspace.RecentSessions = append(out.Workspace.RecentSessions, s)
	}
	return rows.Err()
}

func (r *AnalyticsRepository) assignments(ctx context.Context, programID uuid.UUID, out *ProgramAnalytics) error {
	a := &out.Assignments
	err := r.pool.QueryRow(ctx, `
		SELECT count(*),
		       COALESCE(sum(CASE WHEN jsonb_array_length(pa.target_applicant_ids) > 0
		                         THEN jsonb_array_length(pa.target_applicant_ids)
		                         ELSE (SELECT count(*) FROM applicants a
		                               WHERE a.program_id = pa.program_id AND `+fellowFilter+`
		                                 AND (pa.track_id IS NULL OR a.track_id = pa.track_id))
		                    END), 0)
		FROM program_assignments pa
		WHERE pa.program_id = $1 AND pa.status IN ('published', 'closed')
	`, programID).Scan(&a.Published, &a.Expected)
	if err != nil {
		return fmt.Errorf("assignments: %w", err)
	}
	var avgScore *float64
	err = r.pool.QueryRow(ctx, `
		SELECT count(*),
		       count(*) FILTER (WHERE s.status = 'late'),
		       count(*) FILTER (WHERE s.score IS NOT NULL),
		       (avg(s.score * 100 / NULLIF(pa.max_score, 0)) FILTER (WHERE s.score IS NOT NULL))::float8
		FROM assignment_submissions s
		JOIN program_assignments pa ON pa.id = s.assignment_id
		JOIN applicants a ON a.id = s.applicant_id AND a.deleted_at IS NULL
		WHERE pa.program_id = $1 AND pa.status IN ('published', 'closed')
	`, programID).Scan(&a.Submitted, &a.Late, &a.Graded, &avgScore)
	if err != nil {
		return fmt.Errorf("assignment submissions: %w", err)
	}
	a.SubmissionRate = pct(a.Submitted, a.Expected)
	a.AvgScore = roundPtr(avgScore)
	return nil
}
