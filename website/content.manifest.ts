// The docs site has no text of its own. Every page below is built from the
// Markdown in the repository (docs/) when the site builds, by
// scripts/gen-content.ts. This file only says which source goes on which page,
// in what order, and under what title. Each page is one whole file today, at
// a slug that mirrors its path under docs/. The other selectors remain for a
// page that joins parts of several files.

export type Part =
  // A whole file, without its H1.
  | { file: string; whole: true }
  // Everything between a file's H1 and its first H2.
  | { file: string; intro: true }
  // One section, named by its heading text. Its heading is dropped (the page
  // title replaces it) unless keepHeading is set.
  | { file: string; section: string; keepHeading?: boolean }
  // The block (paragraph, list, table, or code fence) that starts with this
  // text, and the count - 1 blocks after it.
  | { file: string; block: string; count?: number }
  // The rows of one table whose first cell starts with one of these strings.
  | { file: string; table: string; rows: string[] }
  // One list item, shown as a paragraph.
  | { file: string; item: string }
  // A heading that exists only on the site, to join parts cut from different
  // places.
  | { heading: string };

export interface Page {
  slug: string;
  title: string;
  description: string;
  parts: Part[];
}

export interface Redirect {
  /** The old slug, served at /docs/<from>/. */
  from: string;
  /** The slug of the page that replaced it. */
  to: string;
}

export type NavEntry = string | { separator: string } | { folder: string; title: string; pages: string[] };

const whole = (file: string): Part[] => [{ file, whole: true }];

/** A page that is one whole file, at the slug that mirrors its path under docs/. */
const page = (file: string, title: string, description: string): Page => ({
  slug: file.replace(/^docs\//, '').replace(/\.md$/, ''),
  title,
  description,
  parts: whole(file),
});

interface Section {
  title: string;
  pages: Page[];
}

// The nav shows these sections in this order, each page in its listed order.
const sections: Section[] = [
  {
    title: 'Get started',
    pages: [
      {
        slug: 'index',
        title: 'What Writ is',
        description: 'What Writ is and where to find each page of the docs.',
        parts: whole('docs/README.md'),
      },
      page('docs/get-started/quick-start.md', 'Quick start', 'Plan and apply a local stack with writ serve --dev and no cloud account.'),
      page('docs/get-started/install.md', 'Install', 'Install writ with the install script, the container image, Nix, or from source.'),
      page('docs/get-started/compare.md', 'Compare Writ', 'How Writ compares with plain GitLab CI and with other control planes.'),
      page('docs/get-started/limits.md', 'Platforms and limits', 'Supported platforms, how Writ is tested, and current limits.'),
    ],
  },
  {
    title: 'Concepts',
    pages: [
      page('docs/concepts/how-writ-works.md', 'How Writ works', 'How a commit becomes a sealed plan, an approval, and an apply.'),
      page('docs/concepts/security-model.md', 'Security model', 'Where credentials and keys live and the defenses around each run.'),
      page('docs/concepts/glossary.md', 'Glossary', 'The terms the docs use, each with its Terraform equivalent.'),
    ],
  },
  {
    title: 'Use Writ',
    pages: [
      page('docs/use/plan-and-apply.md', 'Plan and apply', 'Plan a commit, approve that plan, and apply it by ID or after a merge.'),
      page('docs/use/control-ui.md', 'Control UI', 'Review plans, stacks, drift, and the audit log in a browser.'),
      page('docs/use/drift.md', 'Drift checks', 'Schedule drift checks and read their results.'),
      page('docs/use/audit-log.md', 'Audit log', 'Query who did what from the control UI, the CLI, or the API.'),
      page('docs/use/adopt-state.md', 'Adopt a state', 'Seal a secret set for a state that Writ didn’t write.'),
      page('docs/use/migrate-state.md', 'Move state from S3', 'Copy a stack’s S3 state into Writ’s http backend, and get it back out.'),
      page('docs/use/import.md', 'Import existing objects', 'Generate resource and import blocks for existing infrastructure and accept the import plan.'),
    ],
  },
  {
    title: 'CLI',
    pages: [
      page('docs/cli/using-the-cli.md', 'Use the CLI', 'Sign in, run everyday commands, and set how the CLI finds its server and token.'),
      page('docs/cli/commands.md', 'Commands', 'Every writ command and flag.'),
      page('docs/cli/json-output.md', 'JSON output', 'The contract for every --json document.'),
      page('docs/cli/errors.md', 'Errors', 'Exit codes, error classes, common messages, and what to do.'),
    ],
  },
  {
    title: 'Coding agents',
    pages: [
      page('docs/agents/agents.md', 'Use Writ with a coding agent', 'Let a coding agent plan through writ mcp without cloud credentials.'),
      page('docs/agents/mcp-reference.md', 'MCP tool reference', 'Inputs, outputs, and refusals of each writ mcp tool.'),
    ],
  },
  {
    title: 'CI and automation',
    pages: [
      page('docs/ci/github-actions.md', 'GitHub Actions', 'Plan, approve, and apply from GitHub Actions with no cloud credential.'),
      page('docs/ci/gitlab-ci.md', 'GitLab CI', 'Plan, approve, and apply from GitLab CI with no cloud credential.'),
      page('docs/ci/webhooks.md', 'Webhooks', 'Have a push or merge reach writ serve in seconds.'),
      page('docs/ci/notifications.md', 'Notifications', 'Send drift, failures, applies, and pending approvals to Slack or a signed webhook.'),
    ],
  },
  {
    title: 'Policies',
    pages: [
      page('docs/policies/write-a-policy.md', 'Write a policy', 'Write a Rego policy, test it with conftest, and load it into writ serve.'),
      page('docs/policies/cookbook.md', 'Policy cookbook', 'Tested Rego rules to copy, grouped by what they protect.'),
      page('docs/policies/reference.md', 'Policy reference', 'Policy config, the input a policy reads, its built-ins, and its bounds.'),
    ],
  },
  {
    title: 'Run a server',
    pages: [
      page('docs/server/deploy.md', 'Deploy', 'Run a team’s writ serve, back it up, and upgrade it.'),
      page('docs/server/sign-in-and-access.md', 'Sign-in and access', 'Set up OIDC sign-in, sessions, teams, and grants.'),
      page('docs/server/approval-rules.md', 'Approval rules', 'Set how many approvals a plan needs by stack, environment, and risk class.'),
      page('docs/server/repositories.md', 'Repositories', 'Add a local, GitHub, or GitLab repository and set its stack rules.'),
      page('docs/server/aws-credentials.md', 'AWS credentials', 'Set up plan and apply roles, S3 state, and provider_env.'),
      page('docs/server/run-isolation.md', 'Run isolation', 'Isolate each OpenTofu step and limit the hosts it reaches.'),
      page('docs/server/secrets.md', 'Secrets and the mask', 'How the mask keeps secrets out of plans and run output, and its limits.'),
      page('docs/server/migrate-from-terraform.md', 'Migrate from Terraform', 'Move a Terraform stack and its state to Writ and OpenTofu.'),
      page('docs/server/config.md', 'Server config', 'Every setting and block of the writ serve config.'),
      page('docs/server/api.md', 'API', 'Every route of writ serve, its token checks, and its limits.'),
    ],
  },
];

export const pages: Page[] = sections.flatMap((s) => s.pages);

export const nav: NavEntry[] = sections.flatMap((s) => [{ separator: s.title }, ...s.pages.map((p) => p.slug)]);

// The flat pages the docs had before they moved into folders. Each old URL,
// /docs/<from>/, gets a static page that sends the reader to its new page, so
// links from before the move keep working.
export const redirects: Redirect[] = [
  { from: 'quick-start', to: 'get-started/quick-start' },
  { from: 'install', to: 'get-started/install' },
  { from: 'status', to: 'get-started/limits' },
  { from: 'compare-gitlab-ci', to: 'get-started/compare' },
  { from: 'compare', to: 'get-started/compare' },
  { from: 'add-repository', to: 'server/repositories' },
  { from: 'webhooks', to: 'ci/webhooks' },
  { from: 'set-up-github-actions', to: 'ci/github-actions' },
  { from: 'set-up-gitlab-ci', to: 'ci/gitlab-ci' },
  { from: 'apply', to: 'use/plan-and-apply' },
  { from: 'approvals', to: 'use/plan-and-apply' },
  { from: 'notifications', to: 'ci/notifications' },
  { from: 'write-a-policy', to: 'policies/write-a-policy' },
  { from: 'policy-cookbook', to: 'policies/cookbook' },
  { from: 'adopt-state', to: 'use/adopt-state' },
  { from: 'migrate-from-terraform', to: 'server/migrate-from-terraform' },
  { from: 'secrets', to: 'server/secrets' },
  { from: 'drift-checks', to: 'use/drift' },
  { from: 'audit-log', to: 'use/audit-log' },
  { from: 'import-bulk', to: 'use/import' },
  { from: 'agents', to: 'agents/agents' },
  { from: 'run', to: 'server/deploy' },
  { from: 'sign-in', to: 'server/sign-in-and-access' },
  { from: 'aws-credentials', to: 'server/aws-credentials' },
  { from: 'run-isolation', to: 'server/run-isolation' },
  { from: 'upgrades', to: 'server/deploy' },
  { from: 'commands', to: 'cli/commands' },
  { from: 'config', to: 'server/config' },
  { from: 'api', to: 'server/api' },
  { from: 'json-output', to: 'cli/json-output' },
  { from: 'errors', to: 'cli/errors' },
  { from: 'policy-reference', to: 'policies/reference' },
  { from: 'agent-reference', to: 'agents/mcp-reference' },
  { from: 'glossary', to: 'concepts/glossary' },
  { from: 'plan-to-apply', to: 'concepts/how-writ-works' },
  { from: 'plan-lifecycle', to: 'concepts/how-writ-works' },
  { from: 'security-model', to: 'concepts/security-model' },
  { from: 'how-run-isolation-works', to: 'server/run-isolation' },
  { from: 'how-sign-in-works', to: 'server/sign-in-and-access' },
  { from: 'how-import-bulk-works', to: 'use/import' },
  { from: 'how-writ-mcp-works', to: 'agents/agents' },
  { from: 'how-the-mask-works', to: 'server/secrets' },
  { from: 'how-aws-credentials-work', to: 'server/aws-credentials' },
];

/** The site path of a page slug. */
export function routeOf(slug: string): string {
  const path = slug.replace(/(^|\/)index$/, '');
  return path === '' ? '/docs' : `/docs/${path}`;
}

// Where a link to a source file lands on the site: each page's file, and each
// old flat file at the page that replaced it.
export const fileRoutes: Record<string, string> = Object.fromEntries([
  ...pages.map((p) => [p.parts.find((part) => 'file' in part)?.file ?? '', routeOf(p.slug)]),
  ...redirects.map((r) => [`docs/${r.from}.md`, routeOf(r.to)]),
]);
