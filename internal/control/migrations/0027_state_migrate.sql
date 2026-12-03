-- The stack@envs whose state writ state migrate moved from S3 to the http
-- backend that writ serve keeps: the serial and lineage it moved, who
-- moved it, and when. The move stored that state as the stack@env's first
-- state version. A plan or an apply of the stack@env whose code still
-- keeps its state on S3 is refused after it, and the timer no longer
-- reads the S3 object.
CREATE TABLE state_migrations (
  env          text NOT NULL,
  stack        text NOT NULL,
  lineage      text NOT NULL,
  serial       bigint NOT NULL,
  person       text NOT NULL,
  migrated_at  bigint NOT NULL,
  PRIMARY KEY (env, stack)
);
