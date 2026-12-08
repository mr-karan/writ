# Rotate or merge state keys

Use `writ serve rekey` to reseal HTTP state, saved plans, and secret sets with the current state key. Writ can serve plans and applies while the command runs.

Run `rekey` as the Writ user. It needs access to the key files and the control database. With Postgres peer authentication, the operating system user also determines the database identity.

1. Back up the control database and every state key file. Keep encrypted offline copies of the keys. A database backup without its keys is useless for recovering [sealed data](../concepts/glossary.md).
2. Create a file of 32 random bytes. Store an encrypted offline copy of the new key before continuing. Give the file to the Writ user with mode `0600` and set the top-level `state_key` to its path.
3. Add the old environment key paths to the top-level `previous_state_keys` list. Remove `key` from each `env` block that should use the shared key. If you replace an existing shared key or move an environment from it to its own `key`, add the shared key's old path to the list too.
4. Deploy the new config. A missing previous key file stops `writ serve` from starting. Wait for the old server process to stop writing with the previous keys before you start resealing.
5. Check which data needs resealing.

   ```sh
   writ serve rekey --config writ.hcl --dry-run
   ```

6. Reseal the data.

   ```sh
   writ serve rekey --config writ.hcl
   ```

7. Run the same command again. Wait for every environment and data kind to report zero resealed, raced, opened by no key, and failed. A race means a writer changed or removed a row during the scan. If no key opens a row, add the missing key to `previous_state_keys` and retry.
8. Remove `previous_state_keys` and deploy. Keep the original keys offline for database backups from before the rotation. Keep them with any archived state or plans from Writ's retired language, which use their original key format.

Use `--env NAME` to check or reseal one environment. Omit the flag for the final verification pass. `rekey` ignores `WRIT_ENV`.

For a dev server, set `state_key` and `previous_state_keys` in its `--config` file and restart it. Give `rekey` a separate HCL file with the same key paths and a `database` setting that points to the dev server's SQLite file or Postgres URL. Relative paths resolve from the config file that contains them.

```hcl
database = "/path/to/dev/control.db"
state_key = "/path/to/keys/shared.key"
previous_state_keys = ["/path/to/dev/keys/dev.key", "/path/to/dev/keys/test.key"]
```

## Roll back to per-environment keys

Keep the new key from the step 4 deploy onward. As soon as that config is active, Writ uses the new key to seal state versions, saved plans, and secret sets for the environments that switch to it.

1. Restore each environment's `key`, remove `state_key`, and add the shared key's path to `previous_state_keys`. Keep any previous keys the rotation still needs. Create and back up an individual key for each environment added during the rotation.
2. Deploy that config with the current binary. Wait for the server process using the shared key for writes to stop.
3. Run `writ serve rekey --config writ.hcl`, then run it again. Confirm that every count for resealed, raced, opened by no key, and failed is zero on the verification pass.
4. Remove `previous_state_keys` and deploy. Key rotation preserves the database schema, so you can use an older binary that supports that schema.

For a dev server, removing `state_key` from its dev config restores the `keys/ENV.key` paths. Remove `state_key` from the separate rekey config too, and list each environment's path as an `env` key override there.

Restoring the pre-rotation database backup discards every state version written after that backup. Restore it with its original keys only if no apply or other state write ran after the backup.
