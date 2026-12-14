# Writ documentation

Writ runs OpenTofu on your server so your CI jobs don't need cloud credentials. To try it on Linux or macOS without a cloud account, follow the [quick start](get-started/quick-start.md).

## Start here

| Task | Guide |
| --- | --- |
| Plan and apply a change on your machine | [Quick start](get-started/quick-start.md) |
| Install the binary, container image, or Nix package | [Install](get-started/install.md) |
| Compare Writ with running OpenTofu in CI | [Compare Writ](get-started/compare.md) |
| Follow a change from review to apply and see when a plan can apply | [How Writ works](concepts/how-writ-works.md) |
| Check platform and OpenTofu requirements | [Platforms and limits](get-started/limits.md) |
| Find out where credentials and state keys live | [Security model](concepts/security-model.md) |

## Plan and apply changes

| Task | Guide |
| --- | --- |
| Sign in and connect the CLI to your server | [Use the CLI](cli/using-the-cli.md) |
| Review a change and apply it after merge | [Plan and apply](use/plan-and-apply.md) |
| Review plans and follow runs in your browser | [Control UI](use/control-ui.md) |
| Check what Writ hides in plans and logs | [Secret masking](server/secrets.md) |

## Set up CI

| Task | Guide |
| --- | --- |
| Plan pull requests on GitHub | [GitHub Actions](ci/github-actions.md) |
| Plan merge requests on GitLab | [GitLab CI](ci/gitlab-ci.md) |
| Post plans and apply results on GitHub or GitLab | [Plan comments](ci/merge-request-comments.md) |
| Send alerts to Slack or a webhook | [Notifications](ci/notifications.md) |

## Understand a result

| Task | Guide |
| --- | --- |
| Find changes made outside OpenTofu | [Drift checks](use/drift.md) |
| Find who applied a change and when | [Audit log](use/audit-log.md) |
| Look up an error and what to do next | [Errors and exit codes](cli/errors.md) |

## Set up a team server

| Task | Guide |
| --- | --- |
| Run Writ on Linux with Postgres, back up, and upgrade | [Deploy a server](server/deploy.md) |
| Choose who can plan and apply changes | [Sign-in and access](server/sign-in-and-access.md) |
| Connect a repository and choose which directories to plan | [Repositories](server/repositories.md) |
| Use separate AWS roles for plans and applies | [AWS credentials](server/aws-credentials.md) |
| Limit file and network access during a run | [Run isolation](server/run-isolation.md) |
| Change the keys that protect state and saved plans | [Rotate or merge state keys](server/rotate-state-keys.md) |

## Manage existing infrastructure

| Task | Guide |
| --- | --- |
| Switch from Terraform to OpenTofu | [Migrate from Terraform](server/migrate-from-terraform.md) |
| Prepare state that Writ didn't write | [Adopt existing state](use/adopt-state.md) |
| Copy the latest state from S3 into Writ | [Move state from S3](use/migrate-state.md) |
| Bring existing infrastructure under OpenTofu management | [Import existing objects](use/import.md) |

## Write policies

| Task | Guide |
| --- | --- |
| Write a Rego rule and test it locally | [Write a policy](policies/write-a-policy.md) |
| Find examples for S3 access or network changes | [Policy cookbook](policies/cookbook.md) |

## Reference

| Task | Guide |
| --- | --- |
| Find a command or flag | [Commands](cli/commands.md) |
| Check the fields a command returns | [JSON output](cli/json-output.md) |
| Look up a server setting | [Server config](server/config.md) |
| Find an HTTP route and its permissions | [API](server/api.md) |
| Check which fields a rule can read | [Policy reference](policies/reference.md) |
| Look up a Writ term | [Glossary](concepts/glossary.md) |

## Contributing

| Task | Guide |
| --- | --- |
| Find the code behind a feature | [Architecture](contributing/architecture.md) |
| Write documentation or interface text | [Writing style](contributing/style.md) |
