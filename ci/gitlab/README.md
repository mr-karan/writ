# GitLab CI/CD components for writ serve

Use `templates/writ-plan.yml` for one plan job per stack and environment. Each job previews a merge request and authenticates with GitLab OIDC.

Run `writ ci gitlab --repo NAME` to print the CI include and server access config. See the [GitLab CI guide](../../docs/ci/gitlab-ci.md).

## Not verified yet

Each item needs a real GitLab project to verify end to end.

- GitLab interpolates `$[[ inputs.stack ]]` and `$[[ inputs.env ]]` in a job name, and takes a stack name with `/` there.
- A job's token carries every claim writ serve requires, as strings, including `ref_protected` as `"true"` or `"false"`, and its `sha` is `$CI_COMMIT_SHA`.
- The values of `user_access_level`.
- `GIT_STRATEGY: none` leaves the job with no checkout, and the image needs only the `writ` binary.
