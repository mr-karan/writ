-- 1 for a preview of an env whose preview_provider_env is a map, which ran
-- with those values in place of the env's provider_env, and refreshed.
ALTER TABLE plans ADD COLUMN preview_env integer NOT NULL DEFAULT 0;
