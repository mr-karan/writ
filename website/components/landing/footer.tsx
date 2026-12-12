import Link from 'next/link';
import landing from '@/content/landing.json';
import { Wordmark } from '@/components/wordmark';
import { site } from '@/lib/site';
import { FooterTheme } from './footer-theme';

export function Footer() {
  return (
    <footer className="foot-band">
      <div className="wrap foot-grid">
        <div className="foot-brand">
          <Link href="/" aria-label="Writ, home" className="brand">
            <Wordmark />
          </Link>
          <p>Open-source OpenTofu control plane in one Go binary. Apache 2.0.</p>
          <div className="foot-theme">
            <FooterTheme />
          </div>
        </div>

        <nav className="foot-cols" aria-label="Footer">
          <div className="foot-col">
            <h3>Docs</h3>
            <Link href="/docs">Overview</Link>
            <Link href="/docs/get-started/quick-start" data-umami-event="quick-start-link" data-umami-event-place="footer">
              Quick start
            </Link>
            <Link href="/docs/concepts/security-model">Security model</Link>
            <Link href="/docs/use/control-ui">Control UI</Link>
            <Link href="/docs/cli/json-output">JSON output</Link>
          </div>

          <div className="foot-col">
            <h3>Compare</h3>
            <Link href="/docs/get-started/compare#writ-vs-running-opentofu-in-ci-github-actions-and-gitlab-ci">Writ vs plain CI</Link>
            <Link href="/docs/get-started/compare#writ-vs-open-source-control-planes">Writ vs Atlantis &amp; Terrakube</Link>
            <Link href="/docs/get-started/compare#writ-vs-hosted-control-planes">Writ vs Spacelift &amp; HCP</Link>
            <Link href="/docs/get-started/limits">Platforms &amp; limits</Link>
          </div>

          <div className="foot-col">
            <h3>Deploy</h3>
            <Link href="/docs/get-started/install">Install options</Link>
            <Link href="/docs/server/deploy">Linux &amp; systemd</Link>
            <Link href="/docs/server/deploy#run-in-a-container">Container image</Link>
          </div>

          <div className="foot-col">
            <h3>Project</h3>
            <a href={site.repo} data-umami-event="github-link" data-umami-event-place="footer">
              GitHub
            </a>
            <a href={`${site.repo}/releases/tag/${landing.version}`}>Release {landing.version}</a>
            <a href="/llms.txt">llms.txt</a>
          </div>
        </nav>
      </div>
    </footer>
  );
}
