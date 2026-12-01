-- The policy rules that denied or warned on each plan at the plan point,
-- one row a rule per set, so the control UI's Policies page counts hits
-- and lists recent hits per rule by index rather than reading every
-- plan's decision. outcome is the rule's worst result on the plan: deny,
-- else warn. A plan that is the same plan as an older request has no id
-- and no rows; the older request has them.
--
-- The rows of plans from before are read from their stored decisions.
-- JSON functions differ between engines, so this migration is a pair of
-- files, one an engine.
CREATE TABLE plan_policy_rule (
  plan_ref      text NOT NULL REFERENCES plans(ref),
  set_name      text NOT NULL,
  rule_name     text NOT NULL,
  outcome       text NOT NULL CHECK (outcome IN ('deny', 'warn')),
  env           text NOT NULL,
  stack         text NOT NULL,
  requested_at  bigint NOT NULL,
  PRIMARY KEY (plan_ref, set_name, rule_name)
);
CREATE INDEX plan_policy_rule_time ON plan_policy_rule (requested_at DESC, plan_ref DESC);
CREATE INDEX plan_policy_rule_set ON plan_policy_rule (set_name, rule_name, requested_at DESC, plan_ref DESC);

INSERT INTO plan_policy_rule (plan_ref, set_name, rule_name, outcome, env, stack, requested_at)
SELECT p.ref, json_extract(r.value, '$.set'), json_extract(r.value, '$.rule'),
  CASE WHEN max(json_extract(r.value, '$.outcome') = 'deny') THEN 'deny' ELSE 'warn' END,
  p.env, p.stack, p.requested_at
FROM plans p, json_each(p.policy, '$.results') r
WHERE p.policy IS NOT NULL AND p.id IS NOT NULL AND json_valid(p.policy)
  AND json_type(p.policy, '$.results') = 'array' AND r.type = 'object'
  AND json_extract(r.value, '$.outcome') IN ('deny', 'warn')
  AND json_type(r.value, '$.set') = 'text'
  AND json_type(r.value, '$.rule') = 'text'
  AND json_extract(r.value, '$.rule') != ''
GROUP BY p.ref, json_extract(r.value, '$.set'), json_extract(r.value, '$.rule');
