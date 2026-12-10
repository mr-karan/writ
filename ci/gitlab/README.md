# GitLab CI/CD components for writ serve

Use `templates/writ-plan.yml` for one plan job per stack and environment. Each job previews a merge request and authenticates with GitLab OIDC.

Run `writ ci gitlab --repo NAME` to print the CI include and server access config. See the [GitLab CI guide](../../docs/ci/gitlab-ci.md).

## The plan job

- It runs only in merge request pipelines.
- It requests an ID token named `WRIT_ID_TOKEN` whose `aud` is the server input. writ serve takes the project and the commit from that token and refuses a `--commit` other than the token's `sha`.
- `GIT_STRATEGY: none` leaves the job with no checkout, so the image needs only the `writ` binary.
- When the merge request has the label `writ-merge-anyway`, it passes `--skip-merge-gate`. See [The merge gate](../../docs/ci/gitlab-ci.md#the-merge-gate).

## Not verified yet

This needs a real GitLab project to verify end to end.

- The `writ-merge-anyway` rule's `variables` set `WRIT_GATE`, and an empty `$WRIT_GATE` adds no argument to the script.
