-- A person may reject a live plan, which ends it rejected, a status the
-- CHECK of plans did not name. The plan keeps who rejected it and why.
-- No row moves.
--
-- As migration 19 does, the CHECK's text is edited in place: a CHECK that
-- takes one more value leaves every row valid.
PRAGMA writable_schema = ON;
UPDATE sqlite_schema SET sql = replace(sql, '''superseded'', ''no-changes''))', '''superseded'', ''no-changes'', ''rejected''))')
  WHERE type = 'table' AND name = 'plans';
PRAGMA writable_schema = RESET;

-- The table refuses the migration unless the edit took, once. As DDL it
-- also changes the schema cookie, so every other connection reads the new
-- CHECK.
CREATE TABLE migration_0024 (ok integer NOT NULL CHECK (ok = 1));
INSERT INTO migration_0024 SELECT count(*) FROM sqlite_schema
  WHERE type = 'table' AND name = 'plans' AND sql LIKE '%''superseded'', ''no-changes'', ''rejected''))%';
DROP TABLE migration_0024;

ALTER TABLE plans ADD COLUMN rejected_person text NOT NULL DEFAULT '';
ALTER TABLE plans ADD COLUMN rejected_display text NOT NULL DEFAULT '';
ALTER TABLE plans ADD COLUMN rejected_why text NOT NULL DEFAULT '';
