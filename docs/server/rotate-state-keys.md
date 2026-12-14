# Rotate or merge state keys

`writ serve rekey` reseals HTTP state, saved plans, and secret sets with the current state key while Writ stays online. Run it as the Writ OS user so it can read key files and authenticate to Postgres (including peer auth).

## Rotate or merge keys

1. Back up the control database and all key files offline (encrypted); backups can't recover [sealed](../concepts/glossary.md) (encrypted with the environment's key) data without them.
2. Create a 32-byte random key file (`0600`, owned by the Writ user), back it up offline, and set top-level `state_key` to its path.
3. Add retiring keys (old env keys, plus any replaced or split shared key) to top-level `previous_state_keys`, and remove `key` from each `env` moving to `state_key`.
4. Deploy (missing previous keys block startup) and wait for old server processes to stop writing.
5. Preview, reseal, and verify:

   ```sh
   writ serve rekey --config writ.hcl --dry-run
   writ serve rekey --config writ.hcl
   ```

   Re-run `writ serve rekey --config writ.hcl` until every environment and data kind reports zero resealed, raced, opened by no key, and failed. (Races are concurrent writes; if no key opens a row, add it to `previous_state_keys` and retry.)
6. Remove `previous_state_keys` and deploy. Keep old keys offline for pre-rotation backups and archived state or plans from Writ's retired language.

Pass `--env NAME` to target one environment, and omit it for final verification (`rekey` ignores `WRIT_ENV`).

For a dev server, set `state_key` and `previous_state_keys` in its `--config`, restart it, and pass `rekey` a separate HCL file with `database` (SQLite path or Postgres URL; relative paths resolve from that file):

```hcl
database = "/path/to/dev/control.db"
state_key = "/path/to/keys/shared.key"
previous_state_keys = ["/path/to/dev/keys/dev.key", "/path/to/dev/keys/test.key"]
```

## Roll back to per-environment keys

Keep the new shared key from step 4 onward, since new writes use it immediately.

1. Restore per-env `key` paths (adding backed-up keys for new environments), remove `state_key`, and list the shared key plus any needed old keys in `previous_state_keys`.
2. Deploy on the current binary, wait for shared-key writers to stop, and run `writ serve rekey --config writ.hcl` twice until all four counts are zero.
3. Remove `previous_state_keys` and deploy (the schema is unchanged, so older compatible binaries work).

On a dev server, remove `state_key` from both dev and rekey configs (restoring `keys/ENV.key`) and list per-env `key` overrides in the rekey config. Restoring a pre-rotation database backup discards later state versions; use it with original keys only if no writes ran afterward.
