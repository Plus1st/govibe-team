ALTER TABLE project_members
    ADD COLUMN display_name TEXT NOT NULL DEFAULT '',
    ADD COLUMN last_active_at TIMESTAMPTZ NOT NULL DEFAULT NOW();

UPDATE project_members
SET display_name = user_id
WHERE display_name = '';

ALTER TABLE tasks
    ADD COLUMN assignee_user_id TEXT NOT NULL DEFAULT '',
    ADD COLUMN assignee_type TEXT NOT NULL DEFAULT '';
