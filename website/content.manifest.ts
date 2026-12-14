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

// The nav shows these sections in this order, aligned with the task tables in docs/README.md.
const sections: Section[] = [
  {
    title: 'Start here',
    pages: [
      {
        slug: 'index',
        title: 'Writ documentation',
        description: 'Try Writ locally, connect GitHub Actions or GitLab CI, and find commands and server settings.',
        parts: whole('docs/README.md'),
      },
      page('docs/get-started/quick-start.md', 'Quick start', 'Plan and apply a local stack on your machine without a cloud account.'),
      page('docs/get-started/install.md', 'Install', 'Install writ with the signed install script, container image, Nix, or from source.'),
      page('docs/get-started/compare.md', 'Compare Writ', 'How Writ compares with running OpenTofu in CI and with other tools.'),
      page('docs/concepts/how-writ-works.md', 'How Writ works', 'See why Writ creates a new plan after merge and when it can apply.'),
      page('docs/get-started/limits.md', 'Platforms and limits', 'Supported operating systems, OpenTofu version, and operational limits.'),
      page('docs/concepts/security-model.md', 'Security model', 'Where cloud credentials and state keys live, and how each run is isolated.'),
    ],
  },
  {
    title: 'Plan and apply',
    pages: [
      page('docs/cli/using-the-cli.md', 'Use the CLI', 'Sign in, run everyday commands, and connect the CLI to your Writ server.'),
      page('docs/use/plan-and-apply.md', 'Plan and apply', 'Review a change before merge and apply the new default-branch plan afterward.'),
      page('docs/use/control-ui.md', 'Control UI', 'Review plans, inspect stacks and drift, and follow runs in your browser.'),
      page('docs/server/secrets.md', 'Secret masking', 'How Writ masks sensitive values in plans, logs, and state reads, and its limits.'),
    ],
  },
  {
    title: 'Set up CI',
    pages: [
      page('docs/ci/github-actions.md', 'GitHub Actions', 'Plan pull requests from GitHub Actions without giving CI cloud credentials.'),
      page('docs/ci/gitlab-ci.md', 'GitLab CI', 'Plan merge requests from GitLab CI without giving CI cloud credentials.'),
      page('docs/ci/merge-request-comments.md', 'Plan comments', 'Post plans on pull requests and merge requests, and apply results after merge.'),
      page('docs/ci/notifications.md', 'Notifications', 'Send drift, failure, apply, and ready-plan alerts to Slack or a webhook.'),
    ],
  },
  {
    title: 'Understand a result',
    pages: [
      page('docs/use/drift.md', 'Drift checks', 'Find changes made outside OpenTofu and separate them from pending code changes.'),
      page('docs/use/audit-log.md', 'Audit log', 'Find who applied a change and when from the browser, CLI, or API.'),
      page('docs/cli/errors.md', 'Errors and exit codes', 'Look up CLI exit codes, error classes, and what to do next.'),
    ],
  },
  {
    title: 'Team server',
    pages: [
      page('docs/server/deploy.md', 'Deploy a server', 'Run Writ on Linux with Postgres or a container image, back up, and upgrade.'),
      page('docs/server/sign-in-and-access.md', 'Sign-in and access', 'Configure OIDC sign-in, sessions, teams, and apply permissions.'),
      page('docs/server/repositories.md', 'Repositories', 'Connect GitHub, GitLab, or local repositories and choose which directories to plan.'),
      page('docs/server/aws-credentials.md', 'AWS credentials', 'Configure separate AWS roles for plans and applies, S3 state, and provider secrets.'),
      page('docs/server/run-isolation.md', 'Run isolation', 'Limit filesystem, process, and network access during each OpenTofu run.'),
      page('docs/server/rotate-state-keys.md', 'Rotate or merge state keys', 'Replace or merge the keys that encrypt state and saved plans while Writ runs.'),
    ],
  },
  {
    title: 'Existing infrastructure',
    pages: [
      page('docs/server/migrate-from-terraform.md', 'Migrate from Terraform', 'Move Terraform stacks and state to OpenTofu 1.13.9 and Writ.'),
      page('docs/use/adopt-state.md', 'Adopt existing state', 'Prepare state written outside Writ so you can plan again.'),
      page('docs/use/migrate-state.md', 'Move state from S3', 'Copy the latest state from S3 into Writ, and copy it back out when needed.'),
      page('docs/use/import.md', 'Import existing objects', 'Generate resource and import blocks for existing cloud objects and verify the plan.'),
    ],
  },
  {
    title: 'Policies',
    pages: [
      page('docs/policies/write-a-policy.md', 'Write a policy', 'Write an OPA Rego rule, test it locally with conftest, and load it on Writ.'),
      page('docs/policies/cookbook.md', 'Policy cookbook', 'Ready-to-use Rego rules for S3 access, network changes, and encryption.'),
    ],
  },
  {
    title: 'Reference',
    pages: [
      page('docs/cli/commands.md', 'Commands', 'Every writ command, subcommand, and flag.'),
      page('docs/cli/json-output.md', 'JSON output', 'Fields and format versions returned by --json commands and webhooks.'),
      page('docs/server/config.md', 'Server config', 'Every setting and block of the writ serve HCL configuration.'),
      page('docs/server/api.md', 'API', 'HTTP routes, token checks, rate limits, and audit guarantees.'),
      page('docs/policies/reference.md', 'Policy reference', 'Policy input fields, evaluation rules, built-ins, and resource bounds.'),
      page('docs/concepts/glossary.md', 'Glossary', 'Definitions of Writ terms and their Terraform equivalents.'),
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
  { from: 'webhooks', to: 'server/repositories' },
  { from: 'ci/webhooks', to: 'server/repositories' },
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
  { from: 'agents', to: 'cli/json-output' },
  { from: 'agents/agents', to: 'cli/json-output' },
  { from: 'agents/mcp-reference', to: 'cli/json-output' },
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
  { from: 'agent-reference', to: 'cli/json-output' },
  { from: 'glossary', to: 'concepts/glossary' },
  { from: 'plan-to-apply', to: 'concepts/how-writ-works' },
  { from: 'plan-lifecycle', to: 'concepts/how-writ-works' },
  { from: 'security-model', to: 'concepts/security-model' },
  { from: 'how-run-isolation-works', to: 'server/run-isolation' },
  { from: 'how-sign-in-works', to: 'server/sign-in-and-access' },
  { from: 'how-import-bulk-works', to: 'use/import' },
  { from: 'how-writ-mcp-works', to: 'cli/json-output' },
  { from: 'how-the-mask-works', to: 'server/secrets' },
  { from: 'how-aws-credentials-work', to: 'server/aws-credentials' },
];

/** The site path of a page slug. */
export function routeOf(slug: string): string {
  const path = slug.replace(/(^|\/)index$/, '');
  return path === '' ? '/docs' : `/docs/${path}`;
}

/** Deterministic per-page social card filename under /social/. */
export function socialCardPath(slug: string): string {
  const clean = slug === 'index' ? 'docs-index' : slug.replace(/\//g, '--');
  return `/social/${clean}.png`;
}

// Where a link to a source file lands on the site: each page's file, and each
// old flat file at the page that replaced it.
export const fileRoutes: Record<string, string> = Object.fromEntries([
  ...pages.map((p) => [p.parts.find((part) => 'file' in part)?.file ?? '', routeOf(p.slug)]),
  ...redirects.map((r) => [`docs/${r.from}.md`, routeOf(r.to)]),
]);
