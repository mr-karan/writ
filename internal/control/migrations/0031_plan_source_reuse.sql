CREATE TABLE ready_notification_sources (
  env           text NOT NULL,
  stack         text NOT NULL,
  repo          text NOT NULL,
  source_commit text NOT NULL,
  source_digest text NOT NULL,
  PRIMARY KEY (env, stack, repo, source_commit, source_digest)
);

INSERT INTO ready_notification_sources (env, stack, repo, source_commit, source_digest)
SELECT DISTINCT env, stack, repo, source_commit, source_digest FROM plans
WHERE ready_notified_at IS NOT NULL;

CREATE TABLE plan_pipeline_reuses (
  origin_issuer     text NOT NULL,
  origin_project_id text NOT NULL,
  origin_pipeline   text NOT NULL,
  plan_ref          text NOT NULL REFERENCES plans(ref) ON DELETE CASCADE,
  PRIMARY KEY (origin_issuer, origin_project_id, origin_pipeline, plan_ref)
);
CREATE INDEX plan_pipeline_reuses_ref ON plan_pipeline_reuses (plan_ref);
