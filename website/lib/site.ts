// Facts about the project that the site repeats in more than one place.
export const site = {
  name: 'Writ',
  url: 'https://writ.mrkaran.dev',
  tagline: 'Run OpenTofu on your own server',
  description:
    'Review OpenTofu plans in GitHub or GitLab without giving CI cloud credentials. After merge, a teammate signs in to apply the new plan in Writ.',
  // The module path in go.mod. Change it here if the repository is published elsewhere.
  repo: 'https://github.com/mr-karan/writ',
  branch: 'main',
  version: 'v0.2.2',
} as const;

/** The URL of a file or directory in the repository, from a path relative to its root. */
export function repoUrl(path: string): string {
  const kind = path.endsWith('/') ? 'tree' : 'blob';
  return `${site.repo}/${kind}/${site.branch}/${path.replace(/\/$/, '')}`;
}

/** Canonical URL for a site path (with trailing slash to match Next.js static export). */
export function canonicalUrl(path: string): string {
  if (path === '' || path === '/') return `${site.url}/`;
  const clean = path.replace(/^\/+|\/+$/g, '');
  return `${site.url}/${clean}/`;
}
