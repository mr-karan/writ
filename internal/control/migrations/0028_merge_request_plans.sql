-- The plans each merge request's or pull request's comment lists: the
-- plans of its own commits, and the plans of the default branch's commit
-- its merge made. A plan is listed by the ref of the request that made
-- it. Only writ serve with a forge's write_token_file writes rows here.
CREATE TABLE merge_request_plans (
  repo           text NOT NULL,
  merge_request  bigint NOT NULL,
  plan_ref       text NOT NULL,
  kind           text NOT NULL,
  at             bigint NOT NULL,
  PRIMARY KEY (repo, merge_request, plan_ref)
);
CREATE INDEX merge_request_plans_ref ON merge_request_plans (plan_ref);
