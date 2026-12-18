package repository

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

func NewPool(ctx context.Context, databaseURL string) (*pgxpool.Pool, error) {
	config, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("pgxpool: parse config: %w", err)
	}

	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, fmt.Errorf("pgxpool: create pool: %w", err)
	}

	if err := pool.Ping(ctx); err != nil {
		return nil, fmt.Errorf("pgxpool: ping: %w", err)
	}
	return pool, nil
}

// AutoMigrateAndSeed ensures all database tables, columns, indexes, and initial seeds exist on startup.
// seedDemoAccounts creates the local demo logins (password admin123); it must be false in production.
func AutoMigrateAndSeed(ctx context.Context, pool *pgxpool.Pool, logger *slog.Logger, seedDemoAccounts bool) error {
	if pool == nil {
		return nil
	}

	schema := `
	CREATE TABLE IF NOT EXISTS organizations (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
		slug VARCHAR(64) UNIQUE NOT NULL,
		name VARCHAR(255) NOT NULL,
		logo_url TEXT,
		status VARCHAR(32) NOT NULL DEFAULT 'approved',
		contact_email VARCHAR(255),
		created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
		updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
	);

	ALTER TABLE organizations ADD COLUMN IF NOT EXISTS status VARCHAR(32) NOT NULL DEFAULT 'approved';
	ALTER TABLE organizations ADD COLUMN IF NOT EXISTS contact_email VARCHAR(255);
	ALTER TABLE organizations ADD COLUMN IF NOT EXISTS admin_email VARCHAR(255);

	CREATE TABLE IF NOT EXISTS users (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
		organization_id UUID REFERENCES organizations(id) ON DELETE SET NULL,
		email VARCHAR(255) UNIQUE NOT NULL,
		password_hash TEXT NOT NULL DEFAULT '',
		name VARCHAR(255) NOT NULL,
		role VARCHAR(32) NOT NULL DEFAULT 'org_admin',
		created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
		updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
	);
	ALTER TABLE users ADD COLUMN IF NOT EXISTS avatar_url TEXT NOT NULL DEFAULT '';
	ALTER TABLE users ADD COLUMN IF NOT EXISTS email_verified BOOLEAN NOT NULL DEFAULT true;
	ALTER TABLE users ADD COLUMN IF NOT EXISTS activation_token VARCHAR(128);
	ALTER TABLE users ADD COLUMN IF NOT EXISTS activation_expires_at TIMESTAMPTZ;
	ALTER TABLE users ADD COLUMN IF NOT EXISTS password_reset_token VARCHAR(128);
	ALTER TABLE users ADD COLUMN IF NOT EXISTS password_reset_expires_at TIMESTAMPTZ;
	CREATE INDEX IF NOT EXISTS idx_users_email ON users(email);
	CREATE INDEX IF NOT EXISTS idx_users_org ON users(organization_id);
	CREATE INDEX IF NOT EXISTS idx_users_activation_token ON users(activation_token) WHERE activation_token IS NOT NULL;
	CREATE INDEX IF NOT EXISTS idx_users_password_reset_token ON users(password_reset_token) WHERE password_reset_token IS NOT NULL;

	CREATE TABLE IF NOT EXISTS invitations (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
		email VARCHAR(255) NOT NULL,
		role VARCHAR(32) NOT NULL DEFAULT 'org_admin',
		organization_id UUID REFERENCES organizations(id) ON DELETE CASCADE,
		token VARCHAR(128) UNIQUE NOT NULL,
		invited_by UUID REFERENCES users(id) ON DELETE SET NULL,
		status VARCHAR(32) NOT NULL DEFAULT 'pending',
		expires_at TIMESTAMPTZ NOT NULL,
		created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
		updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
	);
	CREATE INDEX IF NOT EXISTS idx_invitations_token ON invitations(token);
	CREATE INDEX IF NOT EXISTS idx_invitations_org ON invitations(organization_id);
	CREATE INDEX IF NOT EXISTS idx_invitations_email ON invitations(email);
	CREATE INDEX IF NOT EXISTS idx_invitations_status ON invitations(status);

	CREATE TABLE IF NOT EXISTS programs (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
		organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
		slug VARCHAR(64) NOT NULL,
		name VARCHAR(255) NOT NULL,
		description TEXT,
		image_url TEXT,
		open_date TIMESTAMPTZ NOT NULL DEFAULT now(),
		end_date TIMESTAMPTZ NOT NULL DEFAULT (now() + INTERVAL '180 days'),
		logic_test_duration_minutes INT NOT NULL DEFAULT 30,
		logic_test_passing_score INT NOT NULL DEFAULT 70,
		allow_retake BOOLEAN NOT NULL DEFAULT false,
		status VARCHAR(32) NOT NULL DEFAULT 'published',
		enable_mcq BOOLEAN NOT NULL DEFAULT true,
		enable_ai_interview BOOLEAN NOT NULL DEFAULT true,
		ai_interview_instructions TEXT,
		ai_interview_questions JSONB NOT NULL DEFAULT '[]'::jsonb,
		created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
		updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
		CONSTRAINT uq_org_program_slug UNIQUE (organization_id, slug)
	);
	CREATE INDEX IF NOT EXISTS idx_programs_org ON programs(organization_id);

	ALTER TABLE programs ADD COLUMN IF NOT EXISTS image_url TEXT;
	ALTER TABLE programs ADD COLUMN IF NOT EXISTS enable_mcq BOOLEAN NOT NULL DEFAULT true;
	ALTER TABLE programs ADD COLUMN IF NOT EXISTS enable_ai_interview BOOLEAN NOT NULL DEFAULT true;
	ALTER TABLE programs ADD COLUMN IF NOT EXISTS ai_interview_instructions TEXT;
	ALTER TABLE programs ADD COLUMN IF NOT EXISTS ai_interview_questions JSONB NOT NULL DEFAULT '[]'::jsonb;
	ALTER TABLE programs ADD COLUMN IF NOT EXISTS ai_interview_rubric JSONB;
	ALTER TABLE programs ADD COLUMN IF NOT EXISTS application_stages JSONB NOT NULL DEFAULT '[]'::jsonb;
	ALTER TABLE programs ADD COLUMN IF NOT EXISTS application_form_schema JSONB;
	ALTER TABLE programs ADD COLUMN IF NOT EXISTS candidate_flow JSONB NOT NULL DEFAULT '["fill_form", "mcq_test", "ai_interview"]'::jsonb;
	ALTER TABLE programs ADD COLUMN IF NOT EXISTS preview_token UUID NOT NULL DEFAULT gen_random_uuid();
	ALTER TABLE programs ADD COLUMN IF NOT EXISTS email_templates JSONB;

	CREATE TABLE IF NOT EXISTS question_sets (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
		organization_id UUID REFERENCES organizations(id) ON DELETE CASCADE,
		program_id UUID REFERENCES programs(id) ON DELETE SET NULL,
		name VARCHAR(255) NOT NULL,
		description TEXT,
		category VARCHAR(64) NOT NULL DEFAULT 'General Logic',
		duration_minutes INT NOT NULL DEFAULT 30,
		passing_score INT NOT NULL DEFAULT 70,
		created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
		updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
	);
	CREATE INDEX IF NOT EXISTS idx_question_sets_org ON question_sets(organization_id);
	CREATE INDEX IF NOT EXISTS idx_question_sets_program ON question_sets(program_id);

	ALTER TABLE programs ADD COLUMN IF NOT EXISTS question_set_id UUID REFERENCES question_sets(id) ON DELETE SET NULL;
	CREATE INDEX IF NOT EXISTS idx_programs_question_set ON programs(question_set_id);

	CREATE TABLE IF NOT EXISTS program_tracks (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
		program_id UUID NOT NULL REFERENCES programs(id) ON DELETE CASCADE,
		question_set_id UUID REFERENCES question_sets(id) ON DELETE SET NULL,
		slug VARCHAR(64) NOT NULL,
		name VARCHAR(255) NOT NULL,
		description TEXT,
		enable_mcq BOOLEAN NOT NULL DEFAULT true,
		logic_test_duration_minutes INT NOT NULL DEFAULT 35,
		logic_test_passing_score INT NOT NULL DEFAULT 70,
		allow_retake BOOLEAN NOT NULL DEFAULT false,
		enable_ai_interview BOOLEAN NOT NULL DEFAULT true,
		ai_interview_instructions TEXT,
		ai_interview_questions JSONB NOT NULL DEFAULT '[]'::jsonb,
		created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
		updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
		CONSTRAINT uq_program_track_slug UNIQUE (program_id, slug)
	);
	ALTER TABLE program_tracks ADD COLUMN IF NOT EXISTS question_set_id UUID REFERENCES question_sets(id) ON DELETE SET NULL;
	ALTER TABLE program_tracks ADD COLUMN IF NOT EXISTS ai_interview_rubric JSONB;
	CREATE INDEX IF NOT EXISTS idx_tracks_program ON program_tracks(program_id);
	CREATE INDEX IF NOT EXISTS idx_tracks_question_set ON program_tracks(question_set_id);

	CREATE TABLE IF NOT EXISTS applicants (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
		organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
		program_id UUID NOT NULL REFERENCES programs(id) ON DELETE CASCADE,
		track_id UUID REFERENCES program_tracks(id) ON DELETE SET NULL,
		email VARCHAR(255) NOT NULL,
		full_name VARCHAR(255) NOT NULL,
		phone VARCHAR(64),
		github_url TEXT,
		linkedin_url TEXT,
		resume_url TEXT,
		current_stage VARCHAR(64) NOT NULL DEFAULT 'applied',
		notes TEXT,
		created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
		updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
		CONSTRAINT uq_program_applicant_email UNIQUE (program_id, email)
	);
	ALTER TABLE applicants ADD COLUMN IF NOT EXISTS track_id UUID REFERENCES program_tracks(id) ON DELETE SET NULL;
	ALTER TABLE applicants ADD COLUMN IF NOT EXISTS first_name TEXT;
	ALTER TABLE applicants ADD COLUMN IF NOT EXISTS last_name TEXT;
	ALTER TABLE applicants ADD COLUMN IF NOT EXISTS date_of_birth TEXT;
	ALTER TABLE applicants ADD COLUMN IF NOT EXISTS university TEXT;
	ALTER TABLE applicants ADD COLUMN IF NOT EXISTS major TEXT;
	ALTER TABLE applicants ADD COLUMN IF NOT EXISTS semester TEXT;
	ALTER TABLE applicants ADD COLUMN IF NOT EXISTS referral_source TEXT;
	ALTER TABLE applicants ADD COLUMN IF NOT EXISTS profile_picture_url TEXT;
	ALTER TABLE applicants ADD COLUMN IF NOT EXISTS custom_responses JSONB NOT NULL DEFAULT '{}'::jsonb;
	ALTER TABLE applicants ADD COLUMN IF NOT EXISTS form_submitted BOOLEAN NOT NULL DEFAULT true;
	ALTER TABLE applicants ADD COLUMN IF NOT EXISTS deleted_at TIMESTAMPTZ;
	ALTER TABLE applicants ADD COLUMN IF NOT EXISTS program_room_invited_at TIMESTAMPTZ;
	ALTER TABLE applicants ADD COLUMN IF NOT EXISTS program_room_invited_by UUID REFERENCES users(id) ON DELETE SET NULL;
	ALTER TABLE applicants ADD COLUMN IF NOT EXISTS reviewer_mark DOUBLE PRECISION;
	ALTER TABLE applicants ADD COLUMN IF NOT EXISTS reviewer_notes TEXT;
	CREATE INDEX IF NOT EXISTS idx_applicants_program ON applicants(program_id);
	CREATE INDEX IF NOT EXISTS idx_applicants_track ON applicants(track_id);
	CREATE INDEX IF NOT EXISTS idx_applicants_stage ON applicants(current_stage);
	CREATE INDEX IF NOT EXISTS idx_applicants_deleted_at ON applicants(deleted_at);
	CREATE INDEX IF NOT EXISTS idx_applicants_program_room_invited ON applicants(program_room_invited_at) WHERE program_room_invited_at IS NOT NULL;
	ALTER TABLE applicants DROP CONSTRAINT IF EXISTS uq_program_applicant_email;
	CREATE UNIQUE INDEX IF NOT EXISTS uq_program_applicant_active_email ON applicants(program_id, email) WHERE deleted_at IS NULL;

	CREATE TABLE IF NOT EXISTS mcq_questions (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
		program_id UUID NOT NULL REFERENCES programs(id) ON DELETE CASCADE,
		category VARCHAR(64) NOT NULL,
		question_text TEXT NOT NULL,
		options JSONB NOT NULL,
		correct_option_id VARCHAR(16) NOT NULL,
		explanation TEXT,
		points INT NOT NULL DEFAULT 10,
		created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
		updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
	);
	CREATE INDEX IF NOT EXISTS idx_mcq_program ON mcq_questions(program_id);

	ALTER TABLE mcq_questions ADD COLUMN IF NOT EXISTS track_id UUID REFERENCES program_tracks(id) ON DELETE CASCADE;
	ALTER TABLE mcq_questions ADD COLUMN IF NOT EXISTS question_set_id UUID REFERENCES question_sets(id) ON DELETE CASCADE;
	ALTER TABLE mcq_questions ADD COLUMN IF NOT EXISTS updated_at TIMESTAMPTZ NOT NULL DEFAULT now();
	ALTER TABLE mcq_questions ALTER COLUMN program_id DROP NOT NULL;
	CREATE INDEX IF NOT EXISTS idx_mcq_track ON mcq_questions(track_id);
	CREATE INDEX IF NOT EXISTS idx_mcq_question_set ON mcq_questions(question_set_id);

	CREATE TABLE IF NOT EXISTS test_submissions (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
		applicant_id UUID NOT NULL REFERENCES applicants(id) ON DELETE CASCADE,
		program_id UUID NOT NULL REFERENCES programs(id) ON DELETE CASCADE,
		track_id UUID REFERENCES program_tracks(id) ON DELETE SET NULL,
		test_token VARCHAR(128) UNIQUE NOT NULL,
		status VARCHAR(32) NOT NULL DEFAULT 'in_progress',
		started_at TIMESTAMPTZ NOT NULL DEFAULT now(),
		submitted_at TIMESTAMPTZ,
		completed_at TIMESTAMPTZ,
		answers JSONB NOT NULL DEFAULT '[]'::jsonb,
		total_score INT NOT NULL DEFAULT 0,
		passed BOOLEAN NOT NULL DEFAULT false,
		time_spent_seconds INT NOT NULL DEFAULT 0,
		created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
		updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
	);
	CREATE INDEX IF NOT EXISTS idx_submissions_token ON test_submissions(test_token);
	CREATE INDEX IF NOT EXISTS idx_submissions_applicant ON test_submissions(applicant_id);

	ALTER TABLE test_submissions ADD COLUMN IF NOT EXISTS track_id UUID REFERENCES program_tracks(id) ON DELETE SET NULL;
	ALTER TABLE test_submissions ADD COLUMN IF NOT EXISTS submitted_at TIMESTAMPTZ;
	ALTER TABLE test_submissions ADD COLUMN IF NOT EXISTS completed_at TIMESTAMPTZ;
	CREATE INDEX IF NOT EXISTS idx_submissions_track ON test_submissions(track_id);

	CREATE TABLE IF NOT EXISTS ai_interviews (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
		applicant_id UUID NOT NULL REFERENCES applicants(id) ON DELETE CASCADE,
		program_id UUID NOT NULL REFERENCES programs(id) ON DELETE CASCADE,
		track_id UUID REFERENCES program_tracks(id) ON DELETE SET NULL,
		invite_token VARCHAR(128),
		invitation_token VARCHAR(128),
		status VARCHAR(32) NOT NULL DEFAULT 'invited',
		expires_at TIMESTAMPTZ NOT NULL DEFAULT (now() + INTERVAL '7 days'),
		invitation_expires_at TIMESTAMPTZ NOT NULL DEFAULT (now() + INTERVAL '7 days'),
		started_at TIMESTAMPTZ,
		completed_at TIMESTAMPTZ,
		transcript JSONB NOT NULL DEFAULT '[]'::jsonb,
		summary_evaluation JSONB,
		scorecard_score INT NOT NULL DEFAULT 0,
		recording_status VARCHAR(32) NOT NULL DEFAULT 'pending',
		recording_url TEXT,
		created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
		updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
	);
	CREATE INDEX IF NOT EXISTS idx_ai_interviews_token ON ai_interviews(invite_token);
	CREATE INDEX IF NOT EXISTS idx_ai_interviews_applicant ON ai_interviews(applicant_id);

	ALTER TABLE ai_interviews ADD COLUMN IF NOT EXISTS track_id UUID REFERENCES program_tracks(id) ON DELETE SET NULL;
	ALTER TABLE ai_interviews ADD COLUMN IF NOT EXISTS invitation_token VARCHAR(128);
	ALTER TABLE ai_interviews ADD COLUMN IF NOT EXISTS invitation_expires_at TIMESTAMPTZ NOT NULL DEFAULT (now() + INTERVAL '7 days');
	ALTER TABLE ai_interviews ADD COLUMN IF NOT EXISTS recording_status VARCHAR(32) NOT NULL DEFAULT 'pending';
	ALTER TABLE ai_interviews ADD COLUMN IF NOT EXISTS recording_url TEXT;
	CREATE INDEX IF NOT EXISTS idx_ai_interviews_track ON ai_interviews(track_id);
	CREATE UNIQUE INDEX IF NOT EXISTS idx_ai_interviews_invitation_token ON ai_interviews(invitation_token) WHERE invitation_token IS NOT NULL;

	CREATE TABLE IF NOT EXISTS program_mentors (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
		program_id UUID NOT NULL REFERENCES programs(id) ON DELETE CASCADE,
		user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		role_title VARCHAR(128) NOT NULL DEFAULT 'Mentor',
		bio TEXT NOT NULL DEFAULT '',
		assigned_at TIMESTAMPTZ NOT NULL DEFAULT now(),
		created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
		updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
		CONSTRAINT uq_program_mentor UNIQUE (program_id, user_id)
	);
	CREATE INDEX IF NOT EXISTS idx_program_mentors_user ON program_mentors(user_id);
	CREATE INDEX IF NOT EXISTS idx_program_mentors_program ON program_mentors(program_id);

	ALTER TABLE invitations ADD COLUMN IF NOT EXISTS program_id UUID REFERENCES programs(id) ON DELETE SET NULL;
	CREATE INDEX IF NOT EXISTS idx_invitations_program ON invitations(program_id);

	CREATE TABLE IF NOT EXISTS program_sessions (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
		program_id UUID NOT NULL REFERENCES programs(id) ON DELETE CASCADE,
		track_id UUID REFERENCES program_tracks(id) ON DELETE SET NULL,
		title VARCHAR(255) NOT NULL,
		description TEXT NOT NULL DEFAULT '',
		session_type VARCHAR(64) NOT NULL DEFAULT 'live_lecture',
		start_time TIMESTAMPTZ NOT NULL,
		end_time TIMESTAMPTZ NOT NULL,
		meeting_url TEXT NOT NULL DEFAULT '',
		recording_url TEXT NOT NULL DEFAULT '',
		mentor_id UUID REFERENCES users(id) ON DELETE SET NULL,
		created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
		updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
	);
	CREATE INDEX IF NOT EXISTS idx_program_sessions_program ON program_sessions(program_id, start_time);
	CREATE INDEX IF NOT EXISTS idx_program_sessions_mentor ON program_sessions(mentor_id);
	CREATE INDEX IF NOT EXISTS idx_program_sessions_track ON program_sessions(track_id);

	CREATE TABLE IF NOT EXISTS session_attendances (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
		session_id UUID NOT NULL REFERENCES program_sessions(id) ON DELETE CASCADE,
		applicant_id UUID NOT NULL REFERENCES applicants(id) ON DELETE CASCADE,
		status VARCHAR(32) NOT NULL DEFAULT 'absent',
		checked_in_at TIMESTAMPTZ,
		marked_by UUID REFERENCES users(id) ON DELETE SET NULL,
		notes TEXT NOT NULL DEFAULT '',
		proof_image_url TEXT NOT NULL DEFAULT '',
		created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
		updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
		CONSTRAINT uq_session_attendance UNIQUE (session_id, applicant_id)
	);
	CREATE INDEX IF NOT EXISTS idx_session_attendances_session ON session_attendances(session_id);
	CREATE INDEX IF NOT EXISTS idx_session_attendances_applicant ON session_attendances(applicant_id);

	CREATE TABLE IF NOT EXISTS program_assignments (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
		program_id UUID NOT NULL REFERENCES programs(id) ON DELETE CASCADE,
		track_id UUID REFERENCES program_tracks(id) ON DELETE SET NULL,
		creator_id UUID REFERENCES users(id) ON DELETE SET NULL,
		title VARCHAR(255) NOT NULL,
		description TEXT NOT NULL DEFAULT '',
		due_date TIMESTAMPTZ,
		max_score INT NOT NULL DEFAULT 100,
		attachment_url TEXT NOT NULL DEFAULT '',
		attachment_name TEXT NOT NULL DEFAULT '',
		status VARCHAR(32) NOT NULL DEFAULT 'published',
		created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
		updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
	);
	CREATE INDEX IF NOT EXISTS idx_program_assignments_program ON program_assignments(program_id, due_date);
	CREATE INDEX IF NOT EXISTS idx_program_assignments_track ON program_assignments(track_id);
	CREATE INDEX IF NOT EXISTS idx_program_assignments_creator ON program_assignments(creator_id);

	CREATE TABLE IF NOT EXISTS assignment_submissions (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
		assignment_id UUID NOT NULL REFERENCES program_assignments(id) ON DELETE CASCADE,
		applicant_id UUID NOT NULL REFERENCES applicants(id) ON DELETE CASCADE,
		user_id UUID REFERENCES users(id) ON DELETE SET NULL,
		file_url TEXT NOT NULL DEFAULT '',
		file_name TEXT NOT NULL DEFAULT '',
		file_size BIGINT NOT NULL DEFAULT 0,
		github_url TEXT NOT NULL DEFAULT '',
		notes TEXT NOT NULL DEFAULT '',
		submitted_at TIMESTAMPTZ NOT NULL DEFAULT now(),
		status VARCHAR(32) NOT NULL DEFAULT 'submitted',
		score NUMERIC(5,2),
		feedback TEXT NOT NULL DEFAULT '',
		graded_by UUID REFERENCES users(id) ON DELETE SET NULL,
		graded_at TIMESTAMPTZ,
		created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
		updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
		CONSTRAINT uq_assignment_submission UNIQUE (assignment_id, applicant_id)
	);
	CREATE INDEX IF NOT EXISTS idx_assignment_submissions_assignment ON assignment_submissions(assignment_id);
	CREATE INDEX IF NOT EXISTS idx_assignment_submissions_applicant ON assignment_submissions(applicant_id);

	ALTER TABLE program_assignments ADD COLUMN IF NOT EXISTS target_applicant_ids JSONB NOT NULL DEFAULT '[]'::jsonb;
	CREATE INDEX IF NOT EXISTS idx_program_assignments_target_applicants ON program_assignments USING gin (target_applicant_ids);

	ALTER TABLE program_sessions ADD COLUMN IF NOT EXISTS target_applicant_ids JSONB NOT NULL DEFAULT '[]'::jsonb;
	CREATE INDEX IF NOT EXISTS idx_program_sessions_target_applicants ON program_sessions USING gin (target_applicant_ids);
	ALTER TABLE program_sessions ADD COLUMN IF NOT EXISTS google_calendar_event_id VARCHAR(255) NOT NULL DEFAULT '';
	ALTER TABLE program_sessions ADD COLUMN IF NOT EXISTS google_calendar_html_link TEXT NOT NULL DEFAULT '';
	ALTER TABLE program_sessions ADD COLUMN IF NOT EXISTS workspace_state JSONB NOT NULL DEFAULT '{}'::jsonb;

	ALTER TABLE session_attendances ADD COLUMN IF NOT EXISTS proof_image_url TEXT NOT NULL DEFAULT '';

	CREATE TABLE IF NOT EXISTS badges (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
		applicant_id UUID NOT NULL REFERENCES applicants(id) ON DELETE CASCADE,
		program_id UUID NOT NULL REFERENCES programs(id) ON DELETE CASCADE,
		organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
		badge_type VARCHAR(64) NOT NULL,
		name VARCHAR(255) NOT NULL,
		description TEXT NOT NULL,
		image_url TEXT NOT NULL,
		criteria_url TEXT,
		issued_at TIMESTAMPTZ NOT NULL DEFAULT now(),
		revoked_at TIMESTAMPTZ,
		metadata JSONB DEFAULT '{}'::jsonb,
		created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
		updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
	);
	CREATE UNIQUE INDEX IF NOT EXISTS idx_badges_applicant_type ON badges(applicant_id, badge_type);
	CREATE INDEX IF NOT EXISTS idx_badges_program ON badges(program_id);
	CREATE INDEX IF NOT EXISTS idx_badges_org ON badges(organization_id);

	CREATE TABLE IF NOT EXISTS certificates (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
		certificate_number VARCHAR(64) UNIQUE NOT NULL,
		applicant_id UUID NOT NULL REFERENCES applicants(id) ON DELETE CASCADE,
		program_id UUID NOT NULL REFERENCES programs(id) ON DELETE CASCADE,
		organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
		recipient_name VARCHAR(255) NOT NULL,
		recipient_email VARCHAR(255) NOT NULL,
		program_name VARCHAR(255) NOT NULL,
		track_name VARCHAR(255) DEFAULT '',
		issue_date TIMESTAMPTZ NOT NULL DEFAULT now(),
		completion_date TIMESTAMPTZ NOT NULL DEFAULT now(),
		status VARCHAR(32) NOT NULL DEFAULT 'issued',
		verification_code VARCHAR(128) NOT NULL,
		email_sent_at TIMESTAMPTZ,
		metadata JSONB DEFAULT '{}'::jsonb,
		created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
		updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
	);
	CREATE UNIQUE INDEX IF NOT EXISTS idx_certificates_applicant_program ON certificates(applicant_id, program_id);
	CREATE INDEX IF NOT EXISTS idx_certificates_cert_number ON certificates(certificate_number);
	CREATE INDEX IF NOT EXISTS idx_certificates_program ON certificates(program_id);
	CREATE INDEX IF NOT EXISTS idx_certificates_org ON certificates(organization_id);

	CREATE TABLE IF NOT EXISTS program_github_repos (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
		program_id UUID NOT NULL REFERENCES programs(id) ON DELETE CASCADE,
		owner VARCHAR(100) NOT NULL,
		name VARCHAR(100) NOT NULL,
		full_name VARCHAR(255) NOT NULL,
		html_url TEXT NOT NULL DEFAULT '',
		added_by UUID REFERENCES users(id) ON DELETE SET NULL,
		sync_status VARCHAR(16) NOT NULL DEFAULT 'idle',
		sync_error TEXT NOT NULL DEFAULT '',
		sync_truncated BOOLEAN NOT NULL DEFAULT false,
		sync_started_at TIMESTAMPTZ,
		last_synced_at TIMESTAMPTZ,
		contributions JSONB NOT NULL DEFAULT '{}'::jsonb,
		created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
		updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
	);
	CREATE UNIQUE INDEX IF NOT EXISTS idx_program_github_repos_unique ON program_github_repos(program_id, LOWER(full_name));
	CREATE INDEX IF NOT EXISTS idx_program_github_repos_program ON program_github_repos(program_id);

	CREATE TABLE IF NOT EXISTS session_mentor_attendances (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
		session_id UUID NOT NULL REFERENCES program_sessions(id) ON DELETE CASCADE,
		user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		status VARCHAR(32) NOT NULL DEFAULT 'absent',
		notes TEXT NOT NULL DEFAULT '',
		marked_by UUID REFERENCES users(id) ON DELETE SET NULL,
		created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
		updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
		CONSTRAINT uq_session_mentor_attendance UNIQUE (session_id, user_id)
	);
	CREATE INDEX IF NOT EXISTS idx_session_mentor_attendances_user ON session_mentor_attendances(user_id);

	CREATE TABLE IF NOT EXISTS fellow_groups (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
		program_id UUID NOT NULL REFERENCES programs(id) ON DELETE CASCADE,
		name VARCHAR(120) NOT NULL,
		created_by UUID REFERENCES users(id) ON DELETE SET NULL,
		created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
		updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
	);
	CREATE UNIQUE INDEX IF NOT EXISTS idx_fellow_groups_program_name ON fellow_groups(program_id, LOWER(name));
	CREATE TABLE IF NOT EXISTS fellow_group_members (
		group_id UUID NOT NULL REFERENCES fellow_groups(id) ON DELETE CASCADE,
		applicant_id UUID NOT NULL REFERENCES applicants(id) ON DELETE CASCADE,
		PRIMARY KEY (group_id, applicant_id)
	);
	CREATE INDEX IF NOT EXISTS idx_fellow_group_members_applicant ON fellow_group_members(applicant_id);

	CREATE TABLE IF NOT EXISTS ai_interview_attempts (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
		ai_interview_id UUID NOT NULL REFERENCES ai_interviews(id) ON DELETE CASCADE,
		applicant_id UUID NOT NULL REFERENCES applicants(id) ON DELETE CASCADE,
		started_at TIMESTAMPTZ,
		completed_at TIMESTAMPTZ,
		transcript JSONB NOT NULL DEFAULT '[]'::jsonb,
		summary_evaluation JSONB,
		scorecard_score INT NOT NULL DEFAULT 0,
		recording_status VARCHAR(32) NOT NULL DEFAULT 'pending',
		recording_url TEXT NOT NULL DEFAULT '',
		status VARCHAR(32) NOT NULL DEFAULT 'completed',
		reason TEXT NOT NULL DEFAULT '',
		archived_by UUID REFERENCES users(id) ON DELETE SET NULL,
		archived_at TIMESTAMPTZ NOT NULL DEFAULT now()
	);
	CREATE INDEX IF NOT EXISTS idx_ai_interview_attempts_applicant ON ai_interview_attempts(applicant_id, archived_at DESC);

	-- Deadline for a re-invited take; NULL for first invitations (not enforced)
	ALTER TABLE ai_interviews ADD COLUMN IF NOT EXISTS retake_deadline TIMESTAMPTZ;

	-- Two-way session feedback: fellow to mentor, mentor to fellow (applicant_id is always the fellow)
	CREATE TABLE IF NOT EXISTS session_feedback (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
		session_id UUID NOT NULL REFERENCES program_sessions(id) ON DELETE CASCADE,
		program_id UUID NOT NULL REFERENCES programs(id) ON DELETE CASCADE,
		direction VARCHAR(16) NOT NULL CHECK (direction IN ('to_mentor', 'to_fellow')),
		applicant_id UUID NOT NULL REFERENCES applicants(id) ON DELETE CASCADE,
		author_user_id UUID REFERENCES users(id) ON DELETE SET NULL,
		author_name TEXT NOT NULL DEFAULT '',
		rating SMALLINT CHECK (rating BETWEEN 1 AND 5),
		comment TEXT NOT NULL DEFAULT '',
		created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
		updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
		CONSTRAINT uq_session_feedback UNIQUE (session_id, direction, applicant_id)
	);
	CREATE INDEX IF NOT EXISTS idx_session_feedback_applicant ON session_feedback(applicant_id);
	-- Feedback questions: per-question 1-5 scores, and feedback to the organizers (fellows and mentors).
	-- subject_key is the fellow (applicant) or, for a mentor's feedback to the organizers, the mentor (user).
	ALTER TABLE session_feedback ALTER COLUMN direction TYPE VARCHAR(32);
	ALTER TABLE session_feedback ADD COLUMN IF NOT EXISTS scores JSONB NOT NULL DEFAULT '{}'::jsonb;
	ALTER TABLE session_feedback ADD COLUMN IF NOT EXISTS subject_key TEXT;
	UPDATE session_feedback SET subject_key = applicant_id::text WHERE subject_key IS NULL;
	ALTER TABLE session_feedback ALTER COLUMN subject_key SET NOT NULL;
	ALTER TABLE session_feedback ALTER COLUMN applicant_id DROP NOT NULL;
	ALTER TABLE session_feedback DROP CONSTRAINT IF EXISTS uq_session_feedback;
	CREATE UNIQUE INDEX IF NOT EXISTS uq_session_feedback_subject ON session_feedback(session_id, direction, subject_key);
	ALTER TABLE session_feedback DROP CONSTRAINT IF EXISTS session_feedback_direction_check;
	ALTER TABLE session_feedback ADD CONSTRAINT session_feedback_direction_check
		CHECK (direction IN ('to_mentor', 'to_fellow', 'fellow_to_organizer', 'mentor_to_organizer'));

	-- Recurring sessions: each occurrence is its own program_sessions row linked to a series
	CREATE TABLE IF NOT EXISTS session_series (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
		program_id UUID NOT NULL REFERENCES programs(id) ON DELETE CASCADE,
		rrule TEXT NOT NULL,
		timezone TEXT NOT NULL DEFAULT 'Asia/Jakarta',
		google_calendar_event_id TEXT NOT NULL DEFAULT '',
		created_by UUID REFERENCES users(id) ON DELETE SET NULL,
		created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
		updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
	);
	ALTER TABLE program_sessions ADD COLUMN IF NOT EXISTS series_id UUID REFERENCES session_series(id) ON DELETE SET NULL;
	-- The Google account that owns a session's Calendar event and Meet room ('' = the default account)
	ALTER TABLE program_sessions ADD COLUMN IF NOT EXISTS google_calendar_host VARCHAR(255) NOT NULL DEFAULT '';
	ALTER TABLE session_series ADD COLUMN IF NOT EXISTS google_calendar_host VARCHAR(255) NOT NULL DEFAULT '';
	CREATE INDEX IF NOT EXISTS idx_program_sessions_series ON program_sessions(series_id, start_time);

	-- The recording link FellowHire opened to anyone with the link, until that access is removed again ('' = none)
	ALTER TABLE program_sessions ADD COLUMN IF NOT EXISTS recording_shared_url TEXT NOT NULL DEFAULT '';

	-- When a mentor marks a session as ended in the workspace (opens session feedback)
	ALTER TABLE program_sessions ADD COLUMN IF NOT EXISTS ended_at TIMESTAMPTZ;
	ALTER TABLE program_sessions ADD COLUMN IF NOT EXISTS ended_by UUID REFERENCES users(id) ON DELETE SET NULL;

	-- Reminder emails already sent (session starts soon, assignment due soon), so each goes out once
	CREATE TABLE IF NOT EXISTS reminders_sent (
		kind VARCHAR(40) NOT NULL,
		item_id UUID NOT NULL,
		due_at TIMESTAMPTZ NOT NULL,
		sent_at TIMESTAMPTZ NOT NULL DEFAULT now(),
		PRIMARY KEY (kind, item_id, due_at)
	);

	CREATE TABLE IF NOT EXISTS program_room_content (
		program_id UUID PRIMARY KEY REFERENCES programs(id) ON DELETE CASCADE,
		curriculum JSONB NOT NULL DEFAULT '[]'::jsonb,
		resources JSONB NOT NULL DEFAULT '[]'::jsonb,
		updated_by UUID REFERENCES users(id) ON DELETE SET NULL,
		updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
	);
	-- Where the curriculum was imported from (a Leanpub-style book on GitHub or in a zip)
	ALTER TABLE program_room_content ADD COLUMN IF NOT EXISTS curriculum_source JSONB;

	-- Live-workspace use for program analytics: who opened a session's workspace and each code run
	CREATE TABLE IF NOT EXISTS workspace_activity (
		id BIGSERIAL PRIMARY KEY,
		session_id UUID NOT NULL REFERENCES program_sessions(id) ON DELETE CASCADE,
		program_id UUID NOT NULL REFERENCES programs(id) ON DELETE CASCADE,
		user_id UUID REFERENCES users(id) ON DELETE SET NULL,
		role VARCHAR(32) NOT NULL DEFAULT '',
		kind VARCHAR(32) NOT NULL,
		language VARCHAR(32) NOT NULL DEFAULT '',
		ok BOOLEAN NOT NULL DEFAULT true,
		created_at TIMESTAMPTZ NOT NULL DEFAULT now()
	);
	CREATE INDEX IF NOT EXISTS idx_workspace_activity_program ON workspace_activity(program_id, kind);
	CREATE INDEX IF NOT EXISTS idx_workspace_activity_session ON workspace_activity(session_id);
	`

	if _, err := pool.Exec(ctx, schema); err != nil {
		return fmt.Errorf("automigrate: exec schema: %w", err)
	}
	logger.Info("Database schema verified and migrated successfully")

	// Clean up rogue duplicate organization, user, or temporary question sets strictly created by previous mistake
	_, _ = pool.Exec(ctx, "DELETE FROM users WHERE organization_id = '00000000-0000-0000-0000-000000000004'")
	_, _ = pool.Exec(ctx, "DELETE FROM organizations WHERE id = '00000000-0000-0000-0000-000000000004'")
	_, _ = pool.Exec(ctx, "DELETE FROM mcq_questions WHERE question_set_id = '00000000-0000-0000-0000-000000000040'")
	_, _ = pool.Exec(ctx, "DELETE FROM question_sets WHERE id = '00000000-0000-0000-0000-000000000040'")

	// Seed default organization (if not exists)
	var defaultOrgID string
	seedOrgQuery := `
		INSERT INTO organizations (id, slug, name, logo_url, status, contact_email, created_at, updated_at)
		VALUES ('00000000-0000-0000-0000-000000000001'::uuid, 'acme', 'Acme Academy', '', 'approved', 'contact@acme.org', now(), now())
		ON CONFLICT (id) DO NOTHING
		RETURNING id::text
	`
	if err := pool.QueryRow(ctx, seedOrgQuery).Scan(&defaultOrgID); err != nil {
		_ = pool.QueryRow(ctx, "SELECT id::text FROM organizations WHERE id = '00000000-0000-0000-0000-000000000001'").Scan(&defaultOrgID)
	}

	// Seed local demo Admin & Superadmin logins (never in production: the password is public)
	if seedDemoAccounts {
		passHash, _ := bcrypt.GenerateFromPassword([]byte("admin123"), bcrypt.DefaultCost)
		seedUsersQuery := `
			INSERT INTO users (organization_id, email, password_hash, name, role, created_at, updated_at)
			VALUES 
				($1::uuid, 'admin@acme.org', $2, 'Acme Reviewer Admin', 'org_admin', now(), now()),
				(NULL, 'superadmin@fellowhire.com', $2, 'FellowHire SuperAdmin', 'superadmin', now(), now())
			ON CONFLICT (email) DO UPDATE SET name = EXCLUDED.name, updated_at = now()
		`
		if _, err := pool.Exec(ctx, seedUsersQuery, defaultOrgID, string(passHash)); err != nil {
			logger.Warn("automigrate: seed users error", slog.Any("error", err))
		}
	}

	// Check if a secondary sample organization exists
	var sampleOrgID string
	_ = pool.QueryRow(ctx, "SELECT id::text FROM organizations WHERE id <> '00000000-0000-0000-0000-000000000001' LIMIT 1").Scan(&sampleOrgID)

	// Only seed initial sample company if database has NO organizations other than default primary (fresh database)
	if sampleOrgID == "" {
		seedSampleOrgQuery := `
			INSERT INTO organizations (slug, name, logo_url, status, contact_email, admin_email, created_at, updated_at)
			VALUES ('partner-fellowship', 'Partner Fellowship Network', '', 'approved', 'partner@fellowhire.com', 'partner@fellowhire.com', now(), now())
			RETURNING id::text
		`
		_ = pool.QueryRow(ctx, seedSampleOrgQuery).Scan(&sampleOrgID)
	}

	// Automatic database self-healing on startup:
	// 1. If an organization was registered with a user's contact/admin email, ensure user has org_admin role and organization_id set
	// 2. Ensure any user linked to a company organization has role org_admin (recovers from previous demotion bugs)
	// 3. Backfill empty organization admin_email & contact_email from linked user
	syncUsersQuery := `
		UPDATE users 
		SET organization_id = organizations.id, 
		    role = 'org_admin',
		    updated_at = now()
		FROM organizations
		WHERE organizations.slug <> 'acme'
		  AND (
		    (organizations.admin_email IS NOT NULL AND organizations.admin_email <> '' AND LOWER(organizations.admin_email) = LOWER(users.email))
		    OR (organizations.contact_email IS NOT NULL AND organizations.contact_email <> '' AND LOWER(organizations.contact_email) = LOWER(users.email))
		  )
		  AND (users.organization_id IS NULL OR users.role = 'candidate');

		UPDATE users
		SET role = 'org_admin',
		    updated_at = now()
		FROM organizations
		WHERE users.organization_id = organizations.id
		  AND organizations.slug <> 'acme'
		  AND users.role = 'candidate';

		UPDATE organizations
		SET admin_email = users.email,
		    contact_email = CASE WHEN organizations.contact_email IS NULL OR organizations.contact_email = '' THEN users.email ELSE organizations.contact_email END,
		    updated_at = now()
		FROM users
		WHERE users.organization_id = organizations.id
		  AND organizations.slug <> 'acme'
		  AND (organizations.admin_email IS NULL OR organizations.admin_email = '' OR organizations.contact_email IS NULL OR organizations.contact_email = '');
	`
	if _, err := pool.Exec(ctx, syncUsersQuery); err != nil {
		logger.Warn("automigrate: sync users and orgs error", slog.Any("error", err))
	}

	logger.Info("Database auto-migration and initial seed completed")
	return nil
}
