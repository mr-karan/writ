-- Keep the table if a build made it before the move had a schema version.
CREATE TABLE IF NOT EXISTS state_moves (
  env      text NOT NULL,
  stack    text NOT NULL,
  moved_to text NOT NULL,
  PRIMARY KEY (env, stack)
);
