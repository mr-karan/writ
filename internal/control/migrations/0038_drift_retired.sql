-- An empty stack removed from the default branch leaves the drift
-- target list while its state and index remain available.
ALTER TABLE stack_turns ADD COLUMN drift_retired_at bigint NOT NULL DEFAULT 0;
