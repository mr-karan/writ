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

export const audience = {
  title: 'Why teams stop running tofu apply in CI',
  items: [
    {
      title: 'CI runners hold too much power',
      text: 'Standard GitHub Actions or GitLab jobs need broad cloud write keys to run applies. With Writ, CI only asks for a plan while cloud roles stay on your server.',
    },
    {
      title: 'Manual console edits drift silently',
      text: 'Someone changes a security group by hand and nobody notices until a later deploy breaks. Writ runs scheduled drift checks that separate outside edits from pending code changes.',
    },
    {
      title: 'Paid platforms meter every resource',
      text: 'Hosted control planes bill per resource or per run and gate audit logs behind enterprise tiers. Writ includes policy checks, drift checks, and a synchronous audit log under Apache 2.0.',
    },
    {
      title: "Coding agents write code fast, but shouldn't run apply",
      text: 'Connect Claude Code or another MCP client through writ mcp to inspect state, read policy, and run masked plans. Applies stay with signed-in teammates.',
    },
  ],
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
      title: 'Linux run isolation',
      text: 'Each run executes under a dedicated UID in a private Linux namespace, with an nftables metadata firewall and an optional egress proxy.',
      href: '/docs/server/run-isolation',
    },
    {
      id: 'mask',
      title: 'Single secret mask',
      text: 'Plans, run logs, diagnostics, and the state index pass through one mask that replaces secrets before storage.',
      href: '/docs/server/secrets',
    },
    {
      id: 'state',
      title: 'Postgres or S3 state',
      text: "Store sealed, versioned state in Postgres with Writ's HTTP backend, or keep existing S3 buckets and migrate them later.",
      href: '/docs/use/adopt-state',
    },
    {
      id: 'audit',
      title: 'Synchronous audit log',
      text: 'Writ commits an audit row to Postgres before answering API, control UI, or state requests.',
      href: '/docs/use/audit-log',
    },
    {
      id: 'mcp',
      title: 'MCP server for agents',
      text: 'Connect coding agents via writ mcp to inspect state and request plans, while applies stay with signed-in teammates.',
      href: '/docs/agents/agents',
    },
    {
      id: 'import',
      title: 'Bulk resource import',
      text: 'Run writ import bulk to generate OpenTofu resource and import blocks for existing cloud objects.',
      href: '/docs/use/import',
    },
  ],
} as const;

export const tagline = {
  text: 'Review OpenTofu changes on your Git host, then apply the exact saved plan on your own server.',
} as const;

export const tryIt = {
  title: 'Try Writ locally',
  text: 'Start a dev control plane on loopback SQLite to run plans and inspect them in the control UI.',
  primaryCta: { text: 'Read the quick start', href: '/docs/get-started/quick-start' },
  secondaryLink: { text: 'Install options', href: '/docs/get-started/install' },
  commands: ['writ serve --dev', 'writ repo add /path/to/repo', 'writ plan --remote --default-branch', 'writ apply --remote PLAN_ID'],
} as const;
