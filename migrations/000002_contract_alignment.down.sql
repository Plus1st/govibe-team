ALTER TABLE tasks
    DROP COLUMN IF EXISTS assignee_type,
    DROP COLUMN IF EXISTS assignee_user_id;

ALTER TABLE project_members
    DROP COLUMN IF EXISTS last_active_at,
    DROP COLUMN IF EXISTS display_name;
