// Landing page data, aligned with docs/contributing/style.md and docs/concepts/glossary.md.

export const stageTabs = [
  {
    id: 'plan',
    label: 'Plan',
    heading: "CI can't apply this plan",
    shot: 'plan',
    caption: "Changing keepers would replace random_pet.rotated, so Writ flags the destruction right above Alice's Apply button.",
    fullImageContext: 'of the plan',
    alt: 'The ready plan for edge in dev warns that OpenTofu would replace random_pet.rotated. Apply this plan is available for alice (dev).',
  },
  {
    id: 'overview',
    label: 'Overview',
    heading: 'Find runs that need attention',
    shot: 'overview',
    caption: 'See ready plans, running applies, failed runs, and stacks with state in one place.',
    fullImageContext: 'of the overview',
    alt: 'The overview shows a run in progress, a failed run, and a plan waiting for review.',
  },
  {
    id: 'drift',
    label: 'Drift',
    heading: 'See what changed outside OpenTofu',
    shot: 'stack',
    caption: 'One change happened outside OpenTofu, separate from the five pending changes in your code.',
    fullImageContext: 'of the drift check',
    alt: 'The drift check for app in dev found one outside change and five changes the code would make.',
  },
] as const;

export const compareRows = [
  {
    aspect: 'Cloud credentials',
    plainCi: 'Held by CI jobs via OIDC or runner secrets',
    atlantis: 'Server runs with host credentials',
    hosted: 'Held by third-party SaaS control plane',
    writ: 'Stay on your server; read-only plan role, separate apply role',
  },
  {
    aspect: 'Apply boundary',
    plainCi: 'Stale PR plans or auto-apply on merge',
    atlantis: 'Applies from PR comments before merge by default',
    hosted: 'Saved plans and approvals; governance gated by plan tier',
    writ: 'Exact saved default-branch plan applied by a signed-in person',
  },
  {
    aspect: 'Run isolation',
    plainCi: 'Shared CI runner environment',
    atlantis: 'Runs on the server with host credentials',
    hosted: 'Managed runners or self-hosted worker pools',
    writ: 'Per-run Linux namespaces, dedicated UID, metadata firewall, seccomp, cgroups',
  },
  {
    aspect: 'Secret masking',
    plainCi: 'Raw OpenTofu output in job logs',
    atlantis: 'No masking setting in server config',
    hosted: 'Platform-managed UI and log hiding',
    writ: 'One mask over plans, logs, diagnostics, and state index',
  },
  {
    aspect: 'Policy, drift, and audit',
    plainCi: 'Custom pipeline scripts and scattered job logs',
    atlantis: 'External tooling required',
    hosted: 'Drift and audit logs gated to higher tiers',
    writ: 'OPA Rego, scheduled drift checks, and Postgres audit log built in',
  },
  {
    aspect: 'State backend',
    plainCi: 'Direct runner access to S3 or GitLab HTTP state',
    atlantis: 'External backend (S3, GCS, and others)',
    hosted: 'Managed SaaS state or external backend',
    writ: 'AES-256-GCM encrypted Postgres HTTP backend or existing S3 state',
  },
  {
    aspect: 'License and hosting',
    plainCi: 'Included with CI minutes',
    atlantis: 'Apache 2.0, self-hosted',
    hosted: 'Closed-source SaaS with usage or seat pricing',
    writ: 'Apache 2.0, single Go binary, nothing metered',
  },
] as const;

export const faqItems = [
  {
    q: 'Does Writ run HashiCorp Terraform or OpenTofu?',
    a: "No, Writ only runs OpenTofu 1.13.9 and doesn't execute HashiCorp's terraform binary. You don't have to rewrite your repo just to try it, though: on each run, Writ translates a temporary copy of your .terraform.lock.hcl to registry.opentofu.org at the same versions without touching Git. You'll just want to check your provider sources and backend before switching.",
    href: '/docs/server/migrate-from-terraform',
    linkText: 'Migrate from Terraform',
  },
  {
    q: 'How are untrusted pull request plans isolated?',
    a: 'Since a pull request can contain unreviewed modules or provider config, every team-server run executes under its own Linux UID inside user, mount, PID, and IPC namespaces with a read-only tmpfs root, cgroup v2 limits, a seccomp filter, and nftables rules blocking cloud metadata endpoints. Pull request runs also use the read-only plan role and can never apply.',
    href: '/docs/server/run-isolation',
    linkText: 'Run isolation and egress',
  },
  {
    q: 'Do I have to migrate state out of S3?',
    a: 'No. If your stacks already use backend "s3" with literal config and locking, you can leave them right where they are. Run writ state adopt once so Writ can watch for out-of-band writes, or run writ state migrate later if you would rather keep encrypted state in Writ’s Postgres backend.',
    href: '/docs/use/migrate-state',
    linkText: 'Move state from S3',
  },
  {
    q: 'Which Git hosts, CI systems, and cloud providers work?',
    a: 'Writ reads repositories from GitHub (including GitHub Enterprise Server) and GitLab, with built-in OIDC setup for GitHub Actions and GitLab CI. Built-in short-lived role assumption is AWS STS only right now, while other providers read credentials from server-side provider_env files per environment.',
    href: '/docs/server/aws-credentials',
    linkText: 'AWS roles and provider secrets',
  },
  {
    q: 'What is the catch with pricing and licensing?',
    a: "There's no paid tier, open-core split, or metering on users, runs, or resources, because everything ships in the Apache 2.0 binary. The real catch is that you run it yourself: there's no managed SaaS, so you own the Linux host, Postgres, backups, and upgrades.",
    href: '/docs/get-started/limits',
    linkText: 'Platforms and limits',
  },
  {
    q: 'Does Writ support high availability or multiple server nodes?',
    a: "Not yet. You run one writ serve process per Postgres database, because starting a second process against the same database marks the first one's in-flight runs as failed and takes over its locks. Multi-node active-active isn't built yet.",
    href: '/docs/server/deploy',
    linkText: 'Deploy a server',
  },
] as const;
