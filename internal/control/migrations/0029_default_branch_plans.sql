-- The last change to a stack's sources on a repository's default branch.
-- Updated in the transaction that advances the branch head.
CREATE TABLE default_plan_targets (
  repo          text NOT NULL REFERENCES repos(name) ON DELETE CASCADE,
  stack         text NOT NULL,
  source_commit text NOT NULL,
  source_digest text NOT NULL,
  merge_info    text NOT NULL,
  changed_at    bigint NOT NULL,
  PRIMARY KEY (repo, stack)
);

ALTER TABLE plans ADD COLUMN merge_info text NOT NULL DEFAULT '{}';
CREATE INDEX plans_default_source ON plans (repo, source_ref, env, stack, seq DESC);
