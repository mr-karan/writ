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
SELECT p.ref, r ->> 'set', r ->> 'rule',
  CASE WHEN bool_or(r ->> 'outcome' = 'deny') THEN 'deny' ELSE 'warn' END,
  p.env, p.stack, p.requested_at
FROM plans p
CROSS JOIN LATERAL jsonb_array_elements(CASE WHEN jsonb_typeof(p.policy::jsonb -> 'results') = 'array'
  THEN p.policy::jsonb -> 'results' ELSE '[]'::jsonb END) r
WHERE p.policy IS NOT NULL AND p.id IS NOT NULL
  AND jsonb_typeof(r) = 'object' AND r ->> 'outcome' IN ('deny', 'warn')
  AND jsonb_typeof(r -> 'set') = 'string'
  AND jsonb_typeof(r -> 'rule') = 'string'
  AND (r ->> 'rule') != ''
GROUP BY p.ref, r ->> 'set', r ->> 'rule', p.env, p.stack, p.requested_at;
