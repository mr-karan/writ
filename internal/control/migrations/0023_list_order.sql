-- GET /v1/applies and GET /v1/plans read newest first, in one environment
-- or across every one a caller may read. These indexes give that order so
-- a page stops after its limit.
CREATE INDEX runs_started ON runs (started_at DESC, id DESC);
CREATE INDEX runs_env_started ON runs (env, started_at DESC, id DESC);
CREATE INDEX plans_env_requested ON plans (env, requested_at DESC, ref DESC);
