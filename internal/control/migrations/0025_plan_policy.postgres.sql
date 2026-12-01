-- The policy sets that denied or warned on each plan at the plan point,
-- one row a set, so the control UI's Policies page lists a set's recent
-- plans by index rather than by reading every plan's decision. outcome is
-- the set's worst result: deny, else warn. A plan that is the same plan
-- as an older request has no id and no rows; the older request has them.
-- env, stack, and requested_at copy the plan's, so a list matches what
-- a caller may read and sorts newest first in this table alone.
--
-- The rows of plans from before are read from their stored decisions.
-- JSON functions differ between engines, so this migration is a pair of
-- files, one an engine.
CREATE TABLE plan_policy (
  plan_ref      text NOT NULL REFERENCES plans(ref),
  set_name      text NOT NULL,
  outcome       text NOT NULL CHECK (outcome IN ('deny', 'warn')),
  env           text NOT NULL,
  stack         text NOT NULL,
  requested_at  bigint NOT NULL,
  PRIMARY KEY (plan_ref, set_name)
);
CREATE INDEX plan_policy_set ON plan_policy (set_name, requested_at DESC, plan_ref DESC);

INSERT INTO plan_policy (plan_ref, set_name, outcome, env, stack, requested_at)
SELECT p.ref, r ->> 'set',
  CASE WHEN bool_or(r ->> 'outcome' = 'deny') THEN 'deny' ELSE 'warn' END,
  p.env, p.stack, p.requested_at
FROM plans p
CROSS JOIN LATERAL jsonb_array_elements(CASE WHEN jsonb_typeof(p.policy::jsonb -> 'results') = 'array'
  THEN p.policy::jsonb -> 'results' ELSE '[]'::jsonb END) r
WHERE p.policy IS NOT NULL AND p.id IS NOT NULL
  AND jsonb_typeof(r) = 'object' AND r ->> 'outcome' IN ('deny', 'warn')
  AND jsonb_typeof(r -> 'set') = 'string'
GROUP BY p.ref, r ->> 'set', p.env, p.stack, p.requested_at;
