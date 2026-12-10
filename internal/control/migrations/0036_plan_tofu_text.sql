-- OpenTofu's own text of a plan, `tofu show` of the saved plan, as the
-- mask left it. NULL for a plan made before writ serve kept it, and for a
-- plan whose text the mask refused or OpenTofu did not write:
-- tofu_text_note then says why, in writ's words, and is '' for the first.
ALTER TABLE plans ADD COLUMN tofu_text text;
ALTER TABLE plans ADD COLUMN tofu_text_note text NOT NULL DEFAULT '';
