// Facts about the project that the site repeats in more than one place.
export const site = {
  name: 'Writ',
  tagline: 'Self-hosted control plane for OpenTofu',
  description:
    'Open-source, self-hosted alternative to Terraform Cloud and Spacelift for OpenTofu. Review masked plans on GitHub or GitLab while your server holds cloud credentials, enforces Rego policy, and runs applies.',
  // The module path in go.mod. Change it here if the repository is published elsewhere.
  repo: 'https://github.com/mr-karan/writ',
  branch: 'main',
  version: 'v0.1.35',
} as const;

/** The URL of a file or directory in the repository, from a path relative to its root. */
export function repoUrl(path: string): string {
  const kind = path.endsWith('/') ? 'tree' : 'blob';
  return `${site.repo}/${kind}/${site.branch}/${path.replace(/\/$/, '')}`;
}
