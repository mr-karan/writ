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
-- As migration 24 does, the CHECK's text is edited in place, and SQLite
-- checks no row against the edited text. So the CHECK first takes ready
-- and preview as well, every row moves, a check refuses the migration if
-- a pending or approved row is left, and only then does the CHECK drop
-- pending and approved.
PRAGMA writable_schema = ON;
UPDATE sqlite_schema SET sql = replace(sql, '''no-changes'', ''rejected''))', '''no-changes'', ''rejected'', ''preview'', ''ready''))')
  WHERE type = 'table' AND name = 'plans';
PRAGMA writable_schema = RESET;

-- The table refuses the migration unless the edit took, once. As DDL it
-- also changes the schema cookie, so every other connection reads the new
-- CHECK.
CREATE TABLE migration_0035 (ok integer NOT NULL CHECK (ok = 1));
INSERT INTO migration_0035 SELECT count(*) FROM sqlite_schema
  WHERE type = 'table' AND name = 'plans' AND sql LIKE '%''no-changes'', ''rejected'', ''preview'', ''ready''))%';
DROP TABLE migration_0035;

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

CREATE TABLE migration_0035_rows (left_over integer NOT NULL CHECK (left_over = 0));
INSERT INTO migration_0035_rows SELECT count(*) FROM plans WHERE status IN ('pending', 'approved');
DROP TABLE migration_0035_rows;

PRAGMA writable_schema = ON;
UPDATE sqlite_schema SET sql = replace(sql, '''planning'', ''pending'', ''approved'', ''applying''', '''planning'', ''applying''')
  WHERE type = 'table' AND name = 'plans';
PRAGMA writable_schema = RESET;

CREATE TABLE migration_0035 (ok integer NOT NULL CHECK (ok = 1));
INSERT INTO migration_0035 SELECT count(*) FROM sqlite_schema
  WHERE type = 'table' AND name = 'plans' AND sql LIKE '%''planning'', ''applying'', ''applied'',%' AND sql NOT LIKE '%''pending''%';
DROP TABLE migration_0035;

DROP INDEX plans_live;
CREATE INDEX plans_live ON plans (env, stack, expires_at) WHERE status = 'ready';
DROP INDEX plans_sources;
CREATE INDEX plans_sources ON plans (repo, env, stack, source_digest) WHERE status = 'ready';
