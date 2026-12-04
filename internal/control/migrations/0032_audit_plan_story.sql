ALTER TABLE audit ADD COLUMN parent_request text NOT NULL DEFAULT '';
ALTER TABLE audit ADD COLUMN summary text NOT NULL DEFAULT '';
ALTER TABLE audit ADD COLUMN ci_token_hash text NOT NULL DEFAULT '';
CREATE INDEX audit_parent_request ON audit (parent_request) WHERE parent_request <> '';
