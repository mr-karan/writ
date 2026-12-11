-- 1 for a preview of an env with preview_provider_env = false, which ran
-- with -refresh=false and none of the env's provider_env, so it shows no
-- drift.
ALTER TABLE plans ADD COLUMN no_refresh integer NOT NULL DEFAULT 0;
