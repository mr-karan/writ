# Glossary

Each Writ term has one meaning across the docs, CLI, and UI. Where Terraform or OpenTofu uses another word, the last column lists it.

| Term | Meaning | In Terraform |
| --- | --- | --- |
| stack | A repository directory with `.tf` or `.tofu` files and a committed `.terraform.lock.hcl`. Its name is its path under the repo's `path`, with the repo's `prefix` prepended. See [Repositories](../server/repositories.md). | Root module |
| environment | A target defined by `env "NAME" { ... }` with its own roles, `provider_env`, and `egress` list. It uses the server's shared state key or sets its own. Plans run against `stack@env`, and each `stack@env` has its own state. | Workspace |
| resource | A managed infrastructure declaration: `resource "TYPE" "NAME" { ... }`. | Resource |
| object | The real infrastructure item a provider manages, such as a file or security group. | |
| provider | A Terraform provider binary run by OpenTofu or by `writ import bulk`'s plugin protocol client. | Provider |
| provider configuration | A `provider` block identified by address, such as `aws.west`. | Provider configuration, alias |
| provider uid | A UID from `provider_uids` that OpenTofu and its providers run as, with no supplementary groups and no access to `writ serve`'s keys or database. See [Run isolation and egress](../server/run-isolation.md). | |
| egress proxy | The proxy inside `writ serve` used when `egress_mode` is `report` or `enforce`. Each run executes in a loopback-only network namespace and reaches allowed hosts through this proxy. See [Run isolation and egress](../server/run-isolation.md). | |
| address | OpenTofu's resource identifier in a stack, such as `random_pet.name` or `module.net.aws_subnet.a["eu"]`. | Resource address |
| variable | A stack input declared with `variable`. Variables with `sensitive = true` are secrets. | Input variable |
| output | A value exposed by a stack with `output`. | Output value |
| module | A directory of OpenTofu code called via a `module` block. `writ serve` allows local paths inside the repo, registry addresses, and vetted remote URLs. | Module |
| secret | Any value Writ's mask must strip: OpenTofu `sensitive` values, `sensitive = true` variables, `provider_env` values, and assumed STS credentials. See [Secrets and the mask](../server/secrets.md). | Sensitive value |
| mask | Writ's single masking boundary over every output leaving an OpenTofu run (masked plans, logs, diagnostics, egress hosts, state index rows, and state that `writ state show` and `writ output` print), replacing secrets with `(sensitive)`. | |
| masked plan | OpenTofu's plan JSON after passing through the mask and key allow-list. Stored by `writ serve`, checked by Rego policy, and displayed by the CLI and UI. | |
| secret set | The secrets a run's mask knew, sealed alongside each state version or S3 serial so later runs mask older secrets. States without a secret set need adoption before apply. | |
| seal | Encrypt with an environment's 32-byte key (AES-256-GCM): used for `http`-backend states, saved plans, and secret sets. | |
| state | OpenTofu's record of objects managed by `stack@env`, stored in `writ serve`'s `backend "http" {}` or the stack's `backend "s3"`. | State |
| state version | One stored state snapshot for `stack@env` on the `http` backend. Each apply writes a new version. | State version |
| serial | OpenTofu's monotonic state counter, incremented on each write. Used to identify S3 states. | Serial |
| state token | A per-run token sent via HTTP Basic auth (`TF_HTTP_USERNAME=writ`) for the `http` state backend. Plan tokens are read-only; apply tokens can also lock and write. Revoked when the run ends; only its SHA-256 is stored. | |
| lock | OpenTofu's exclusive claim on state during an apply (`LOCK` on the `http` backend, or lockfile/DynamoDB on S3). | State lock |
| state index | Control-database rows recording each managed resource's address, type, provider, and allow-listed identifying attributes (`id`, `arn`, `identifier`, `region`, `namespace`, `modify_index`). Written only by the mask. See [The state index](how-writ-works.md#the-state-index). | |
| row | One record in a control database table. | |
| plan | The changes OpenTofu proposes for one commit of `stack@env`, or `writ plan --remote`. | Plan |
| commit plan | A plan generated from a Git commit fetched by `writ serve`. | |
| saved plan | Binary output of `tofu plan -out`, sealed with the environment key. Applied by `tofu apply`; never served by any API route. | Saved plan |
| risk class | Change category used by grants: `create`, `update`, `replace`, `delete`, or `data-loss`. In OpenTofu plans, `forget` maps to `delete` and `import` adds `create`. `data-loss` is added when a delete or replacement destroys a resource listed in [Data loss resource types](../server/config.md#data-loss-resource-types). | |
| apply | Running a saved default-branch plan on `writ serve`, or `writ apply --remote`. | Apply |
| run | One apply started by `writ serve`, listed by `writ runs --remote`. | Run |
| actor | The principal recorded as starting a run. | |
| audit log | Synchronous database log of every request to the API, control UI, and state backend, plus internal server events. Excludes `GET /healthz`, `GET /v1/server`, and per-address rate-limited 429s. | Audit trail |
| policy | Rego rules from `policy` blocks in server config, evaluated at plan creation and again before apply. See [Write and test policies](../policies/write-a-policy.md). | Policy as code |
| policy set | A directory of `.rego` files configured in a `policy` `set` block as `mandatory`, `advisory`, or `overridable`. | Policy set |
| drift | A difference between real infrastructure and state or default-branch code. | Drift |
| drift check | A scheduled plan of a stack's default-branch head to detect outside and code drift. Never applied. | Drift detection, health assessment |
| unapplied | A drift check's status when it found no change outside OpenTofu, only merged default-branch code not applied yet. It isn't drift: the stack waits to apply. | |
| notifier | A `notify` block target (`slack` or `webhook`) that receives event notifications from `writ serve`. See [Notifications](../ci/notifications.md). | |
| agent | A language-model-driven program that edits code and calls `writ`. | |
| control plane | The `writ serve` server that plans commits, enforces grants and policies, runs saved plans, and writes the audit log. | HCP Terraform (remote runs) |
| dev control plane | `writ serve --dev`: single-user server on loopback with SQLite, auto-discovered by CLI commands. | |
| issuer | A trusted OIDC issuer configured in `issuer "NAME"`: `github-actions`, `gitlab-ci`, or `people`. | |
| identity | Config-defined name shared by issuers belonging to the same Git host or IdP, used to build stable person IDs. See [Sign-in and access](../server/sign-in-and-access.md). | |
| person id | `IDENTITY/user/ID` (for example `github/user/1001` or `gitlab/user/1001`). | |
| principal | The verified caller behind a token or session: a CI job (and its triggering user) or a signed-in person. | |
| session | A `writ login` (`cli`) or control UI (`browser`) sign-in, valid for `session_ttl` (12h default) with no refresh. Only the token's SHA-256 is stored. | |
| control UI | Built-in web interface served by `writ serve` under `/ui/`. See [Control UI](../use/control-ui.md). | |
| team | A named claim-matching rule on one issuer. Any token matching all claims in `match` belongs to the team. | Team |
| grant | A rule granting teams operations (`read`, `plan`, `apply`, `override`, `adopt`, `admin`) and risk classes on matching `stack@env`. | Permission |
| repository | A GitHub repository, GitLab project, or local Git dir under `--dev` registered with `writ serve`, short form "repo". See [Repositories](../server/repositories.md). | VCS connection |
| forge | A configured Git host (`forge` block, `github` or `gitlab`) accessed with a read-only token file. | VCS provider |
| override | An exception for an overridable policy deny. Uses an `override` grant and a recorded reason of 10 to 500 characters. | |
| adoption | `writ state adopt`: sealing a secret set for state Writ didn't write, with a recorded reason. Distinct from importing objects into code. See [Adopt existing state](../use/adopt-state.md). | |
| migration | `writ state migrate`: copying a stack's newest S3 state into Writ's `http` backend as its first state version, after which Writ refuses plans whose code still says `backend "s3"`. See [Move a stack's state from S3 to Writ](../use/migrate-state.md). | |
| import | Bringing existing objects under OpenTofu management via `import` blocks (often generated by `writ import bulk`). See [Import existing objects](../use/import.md). | Import |
| superseded | Terminal plan status when state, the source branch, or a newer plan replaces it. | |
| ready | A plan of the default branch with changes that Writ has saved. Apply requires a current default-branch plan, an apply grant, and a policy decision that permits apply. | |
| preview | Terminal status of a plan of any other branch or commit that has changes. Writ keeps its changes to read and no saved plan, so it never applies. See [Plan and apply](../use/plan-and-apply.md). | |
| merge gate | Writ's check of a merge request's plan job: the job fails while the default branch has merged changes to the stack that aren't applied. See [The merge gate](../ci/gitlab-ci.md#the-merge-gate). | |
| rejected | A terminal status for plans rejected in older versions. The plan timeline records who rejected the plan and why. | |
