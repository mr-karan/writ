-- A person may reject a live plan, which ends it rejected, a status the
-- CHECK of plans did not name. The plan keeps who rejected it and why.
-- SQLite cannot alter a CHECK, so this migration is a pair of files, one
-- an engine. No row moves.
ALTER TABLE plans DROP CONSTRAINT plans_status;
ALTER TABLE plans ADD CONSTRAINT plans_status CHECK (status IN ('planning', 'pending', 'approved', 'applying', 'applied',
  'no-changes', 'refused', 'failed', 'expired', 'superseded', 'rejected'));
ALTER TABLE plans ADD COLUMN rejected_person text NOT NULL DEFAULT '';
ALTER TABLE plans ADD COLUMN rejected_display text NOT NULL DEFAULT '';
ALTER TABLE plans ADD COLUMN rejected_why text NOT NULL DEFAULT '';
