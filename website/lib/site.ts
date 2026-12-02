// Facts about the project that the site repeats in more than one place.
export const site = {
  name: 'Writ',
  tagline: 'Plan, approve, and apply OpenTofu on your own server',
  description:
    'Self-hosted control plane for OpenTofu. Writ plans every commit, checks policy, waits for a teammate to approve, and applies exactly that plan.',
  // The module path in go.mod. Change it here if the repository is published elsewhere.
  repo: 'https://github.com/mr-karan/writ',
  branch: 'main',
} as const;

/** The URL of a file or directory in the repository, from a path relative to its root. */
export function repoUrl(path: string): string {
  const kind = path.endsWith('/') ? 'tree' : 'blob';
  return `${site.repo}/${kind}/${site.branch}/${path.replace(/\/$/, '')}`;
}
