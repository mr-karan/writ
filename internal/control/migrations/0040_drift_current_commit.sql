-- The newest commit of the default branch at which the stack's sources are
-- the ones the check planned. '' when no commit is known to be.
ALTER TABLE drift_checks ADD COLUMN current_commit text NOT NULL DEFAULT '';
UPDATE drift_checks SET current_commit = source_commit;
