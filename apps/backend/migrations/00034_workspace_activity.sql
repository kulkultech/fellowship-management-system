-- +goose Up
-- Migration 00034: Live-workspace use for program analytics. One row each time someone opens a
-- session's workspace ('join') or runs a code file ('code_run', with its language and whether it ran
-- without errors).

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

-- +goose Down
DROP TABLE IF EXISTS workspace_activity;
