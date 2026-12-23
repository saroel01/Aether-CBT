-- tab_switch_count decides when to lock a student and starts again after every unlock.
-- exit_total never goes down, so the supervisor still sees how often a student left.
ALTER TABLE cek_login ADD COLUMN exit_total INTEGER NOT NULL DEFAULT 0;
ALTER TABLE cek_login_history ADD COLUMN exit_total INTEGER NOT NULL DEFAULT 0;
UPDATE cek_login SET exit_total = COALESCE(tab_switch_count, 0);
UPDATE cek_login_history SET exit_total = COALESCE(tab_switch_count, 0);
