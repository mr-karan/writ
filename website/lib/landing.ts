// Landing page copy, aligned with docs/contributing/style.md and docs/concepts/glossary.md.
// Code blocks and terminal outputs come from content/landing.json (generated
// from README.md and docs/ by scripts/gen-content.ts).

export const hero = {
  subheadLead: 'Writ is that server:',
  subheadBody:
    'an open-source control plane for OpenTofu in one Go binary. It keeps your cloud credentials, so CI only asks for plans and a person on your team applies each merged change.',
  primaryCta: { text: 'Run Writ locally', href: '/docs/get-started/quick-start' },
  secondaryLink: { text: 'How it works', href: '#how' },
  proof: ['Apache 2.0', 'nothing metered'] as const,
  boundary: {
    leftWho: 'CI job',
    leftAction: 'asks for a plan',
    leftChip: 'cloud credentials: none',
    rightWho: 'writ serve',
    rightAction: 'on your server',
    rightChip: 'apply role, when a person applies',
  },
} as const;

export const stage = {
  title: 'Review and apply in the control UI',
  tabs: [
    {
      id: 'plan',
      label: 'Plan',
      shot: 'plan',
      alt: 'Writ saved plan view showing a ready default-branch plan with an enabled Apply this plan button and masked resource changes.',
    },
    {
      id: 'overview',
      label: 'Overview',
      shot: 'overview',
      alt: 'Writ control UI overview showing active runs, failed runs, drifted stacks, and stacks with state.',
    },
    {
      id: 'drift',
      label: 'Drift',
      shot: 'stack',
      alt: 'Writ stack drift view separating outside infrastructure changes from pending code changes.',
    },
  ],
} as const;

export const sprawl = {
  eyebrow: 'Already in core',
  title: 'CI glue and a SaaS bill. Or one Go binary.',
  subhead:
    'Role separation, sealed state, OPA Rego policy, secret masking, drift checks, audit logs, and an MCP server ship in one binary and run next to Postgres.',
  beforeLabel: 'Typical OpenTofu stack',
  beforeFoot: 'scattered keys · fragile scripts · metered tiers',
  beforeItems: [
    { name: 'CI apply jobs', note: 'broad cloud keys' },
    { name: 'Wrapper scripts', note: 'custom lock glue' },
    { name: 'Conftest in CI', note: 'PR can edit' },
    { name: 'Drift cron jobs', note: 'noisy failures' },
    { name: 'Log scrubbers', note: 'best-effort regex' },
    { name: 'HCP Terraform', note: '$0.10 / resource' },
    { name: 'Spacelift', note: 'from $399 / mo' },
    { name: 'Enterprise audit', note: 'gated tier' },
  ],
  afterLabel: 'writ serve',
  afterMeta: 'one binary · one server',
  afterFoot: 'Apache 2.0 · nothing metered',
  afterItems: [
    'plan & apply roles',
    'sealed state',
    'S3 or Postgres',
    'OPA / Rego policy',
    'secret mask',
    'drift checks',
    'control UI',
    'audit log',
    'Linux isolation',
    'writ mcp',
    'bulk import',
    'Slack & webhooks',
  ],
  linkText: 'Compare with CI, Atlantis, Terrakube, and hosted platforms',
  linkHref: '/docs/get-started/compare',
} as const;

export const compare = {
  eyebrow: 'Writ vs plain CI',
  title: "What plain CI can't enforce.",
  subhead:
    'GitHub Actions and GitLab CI are great at running tests. They are a poor trust boundary for cloud write credentials and production applies.',
  rows: [
    {
      topic: 'Cloud write credentials',
      ciMark: 'no' as const,
      ciText: 'Held by CI runners via OIDC or static secrets, reachable by pipeline jobs.',
      writText: 'Stay on writ serve. Uses plan_role for plans and apply_role only when a signed-in person applies.',
    },
    {
      topic: 'What gets applied',
      ciMark: 'partial' as const,
      ciText: 'PR plan artifacts that go stale, or unreviewed auto-apply after merge.',
      writText: 'The exact sealed default-branch plan. Refused if state, code, or a newer plan moved.',
    },
    {
      topic: 'OPA / Rego policy',
      ciMark: 'partial' as const,
      ciText: 'Evaluated inside the pipeline, where a pull request can edit or skip the step.',
      writText: 'Evaluated on your server at plan time and again before apply. Mandatory denies cannot be bypassed.',
    },
    {
      topic: 'Secrets in plans and logs',
      ciMark: 'no' as const,
      ciText: 'Raw tofu output streams straight into CI job logs.',
      writText: 'One differential-tested mask scrubs plans, run logs, diagnostics, and the state index before storage.',
    },
    {
      topic: 'Drift detection',
      ciMark: 'partial' as const,
      ciText: 'Scheduled pipelines that fail builds without separating console edits from pending code.',
      writText: 'Built-in scheduled checks separate outside changes from code changes, with UI, Slack, and webhook alerts.',
    },
    {
      topic: 'Audit trail',
      ciMark: 'partial' as const,
      ciText: 'Scattered across CI job histories and retention limits.',
      writText: 'Synchronous Postgres audit row committed before each response, queryable in the UI, CLI, and API.',
    },
    {
      topic: 'Coding agents',
      ciMark: 'no' as const,
      ciText: 'No boundary between agent plans and cloud write access.',
      writText: 'Built-in writ mcp gives agents read and plan access with zero cloud credentials or apply rights.',
    },
  ],
  linkText: 'See the full comparison (CI, Atlantis, OTF, Terrakube, Spacelift, HCP Terraform)',
  linkHref: '/docs/get-started/compare',
} as const;

export const benefits = {
  title: 'How Writ protects production changes',
  credentials: {
    title: 'Cloud credentials stay on your server',
    text: 'Writ assumes a read-only plan role for pull requests, and switches to the apply role only when a signed-in teammate applies a merged commit.',
    href: '/docs/server/aws-credentials',
    linkText: 'AWS roles and credentials',
  },
  policy: {
    title: 'Block unsafe changes with Rego',
    text: 'OPA Rego policies check masked plans at plan time and again before apply. Mandatory denials stop the apply; warnings show up on the plan before review.',
    href: '/docs/policies/write-a-policy',
    linkText: 'Write a policy',
    termTitle: 'writ plan --remote (exit 1)',
  },
  drift: {
    title: 'Spot changes made outside OpenTofu',
    text: 'Scheduled drift checks separate outside changes from pending code changes and send alerts to Slack or webhooks.',
    href: '/docs/use/drift',
    linkText: 'Drift checks',
    alt: 'A stack drift table in the Writ control UI separating changes made outside OpenTofu from code changes.',
  },
} as const;

export const workflow = {
  title: 'From pull request to apply',
  steps: [
    {
      num: '01',
      title: 'Plan the pull request',
      text: 'CI requests a plan for the commit so reviewers see masked resource changes on GitHub or GitLab.',
    },
    {
      num: '02',
      title: 'Plan the merged commit',
      text: 'Writ fetches the merged commit by SHA and saves a plan inside an isolated Linux namespace under Rego policy.',
    },
    {
      num: '03',
      title: 'Apply and audit',
      text: 'A signed-in teammate applies that saved plan from the control UI or CLI, and Writ writes the run to Postgres.',
    },
  ],
} as const;

export const features = {
  title: 'Everything included in one binary',
  items: [
    {
      id: 'isolation',
      num: '01',
      title: 'Linux run isolation',
      text: 'Each run executes under a dedicated UID in a private Linux namespace, with an nftables metadata firewall and an optional egress proxy.',
      tag: 'userns · nftables · seccomp',
      href: '/docs/server/run-isolation',
    },
    {
      id: 'mask',
      num: '02',
      title: 'Single secret mask',
      text: 'Plans, run logs, diagnostics, and the state index pass through one mask that replaces secrets before storage.',
      tag: 'differential test · fuzzer',
      href: '/docs/server/secrets',
    },
    {
      id: 'state',
      num: '03',
      title: 'Postgres or S3 state',
      text: "Store sealed, versioned state in Postgres with Writ's HTTP backend, or keep existing S3 buckets and migrate them later.",
      tag: 'AES-256-GCM · backend "s3"',
      href: '/docs/use/adopt-state',
    },
    {
      id: 'audit',
      num: '04',
      title: 'Synchronous audit log',
      text: 'Writ commits an audit row to Postgres before answering API, control UI, or state requests.',
      tag: 'Postgres · pre-response',
      href: '/docs/use/audit-log',
    },
    {
      id: 'mcp',
      num: '05',
      title: 'MCP server for agents',
      text: 'Connect coding agents via writ mcp to inspect state and request plans, while applies stay with signed-in teammates.',
      tag: 'writ mcp · plan only',
      href: '/docs/agents/agents',
    },
    {
      id: 'import',
      num: '06',
      title: 'Bulk resource import',
      text: 'Run writ import bulk to generate OpenTofu resource and import blocks for existing cloud objects.',
      tag: 'writ import bulk',
      href: '/docs/use/import',
    },
  ],
} as const;

export const tagline = {
  text: 'Review OpenTofu changes on your Git host, then apply the exact saved plan on your own server.',
} as const;

export const commitments = [
  {
    eyebrow: 'License',
    title: 'Apache 2.0',
    text: 'Policy enforcement, drift checks, the control UI, and synchronous audit logs ship in core. No seat, run, or resource metering.',
  },
  {
    eyebrow: 'Zero lock-in',
    title: 'Keep S3 or move anytime',
    text: "Use Writ's sealed Postgres HTTP backend or keep your existing S3 state buckets. Migrate state in either direction when you want.",
  },
  {
    eyebrow: 'Small footprint',
    title: 'One Go binary + Postgres',
    text: 'No Redis, no worker fleet, and no Kubernetes cluster required. Local dev mode boots on SQLite in about 100 ms.',
  },
] as const;

export const tryIt = {
  title: 'Run it yourself, or hand setup to your agent.',
  text: 'One Go binary and Postgres in production, or loopback SQLite locally with no cloud account.',
  primaryCta: { text: 'Read the quick start', href: '/docs/get-started/quick-start' },
  secondaryLink: { text: 'Install options', href: '/docs/get-started/install' },
  agentPrompt:
    'Install Writ and set up a local OpenTofu control plane on this machine. Follow https://writ.mrkaran.dev/raw/get-started/quick-start.md, install writ with the signed install script, start writ serve --dev, and connect writ mcp so you can plan stacks without cloud credentials.',
} as const;
