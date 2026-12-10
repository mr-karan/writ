-- A plan with changes of any ref but its repository's default branch ends
-- preview, a status the CHECK of plans did not name, and keeps no saved
-- plan. A live plan of a repository's other ref, which could never
-- apply, becomes a preview now, with the move in its events. A plan of
-- no repository keeps its status.
--
-- A live plan is stored as ready, the status Writ shows, in place of the
-- pending and approved of plan review, in plans and in plan_events. An
-- event of an approval or its withdrawal, from one of the two to the
-- other, keeps both so the plan's timeline still shows it. rejected stays
-- for the plans a person rejected before.
--
-- SQLite cannot alter a CHECK, so this migration is a pair of files, one
-- an engine.
ALTER TABLE plans DROP CONSTRAINT plans_status;

INSERT INTO plan_events (plan_ref, at, from_status, to_status, reason)
  SELECT ref, {{now}}, 'ready', 'preview', 'a plan of a branch other than the default branch never applies'
  FROM plans WHERE status IN ('pending', 'approved') AND EXISTS (SELECT 1 FROM repos r WHERE r.name = plans.repo
    AND NOT (plans.source_ref = 'refs/heads/' || r.default_branch AND plans.source_ref_check = 'on-ref'));
UPDATE plans SET status = 'preview', saved = NULL, expires_at = NULL
  WHERE status IN ('pending', 'approved') AND EXISTS (SELECT 1 FROM repos r WHERE r.name = plans.repo
    AND NOT (plans.source_ref = 'refs/heads/' || r.default_branch AND plans.source_ref_check = 'on-ref'));
UPDATE plans SET status = 'ready' WHERE status IN ('pending', 'approved');
UPDATE plan_events SET from_status = 'ready' WHERE from_status IN ('pending', 'approved') AND to_status NOT IN ('pending', 'approved');
UPDATE plan_events SET to_status = 'ready' WHERE to_status IN ('pending', 'approved') AND from_status NOT IN ('pending', 'approved');

ALTER TABLE plans ADD CONSTRAINT plans_status CHECK (status IN ('planning', 'ready', 'applying', 'applied',
  'no-changes', 'refused', 'failed', 'expired', 'superseded', 'rejected', 'preview'));

DROP INDEX plans_live;
CREATE INDEX plans_live ON plans (env, stack, expires_at) WHERE status = 'ready';
DROP INDEX plans_sources;
CREATE INDEX plans_sources ON plans (repo, env, stack, source_digest) WHERE status = 'ready';
