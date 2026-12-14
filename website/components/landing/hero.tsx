import Link from 'next/link';
import landing from '@/content/landing.json';
import { CopyButton } from './copy-button';
import { Stage } from './stage';

export function Hero() {
  return (
    <section className="hero-sec wrap" aria-labelledby="h-hero">
      <div className="hero-grid">
        <div className="hero-copy">
          <h1 id="h-hero" className="hero-title">
            Self-hosted control plane for OpenTofu
          </h1>
          <p className="hero-sub">
            CI can plan your pull requests without holding cloud credentials. After you merge, Writ plans the change
            again on your server and waits for a person with permission to apply it.
          </p>
          <div className="hero-actions">
            <Link
              className="btn btn-primary"
              href="/docs/get-started/quick-start"
              data-umami-event="quick-start-link"
              data-umami-event-place="hero"
            >
              Try Writ locally
            </Link>
            <Link className="text-link" href="/docs/server/migrate-from-terraform">
              Migrate from Terraform
            </Link>
          </div>
        </div>

        <Stage />

        <div id="try" className="hero-try">
          <div className="try-box">
            <div className="try-head">
              <h2 className="try-heading">Run locally</h2>
              <CopyButton text={landing.setupCommands} className="copy-btn" event="copy-setup" />
            </div>
            <pre className="try-pre" tabIndex={0} role="group" aria-label="Install and start Writ locally">
              <code>{landing.setupCommands}</code>
            </pre>
          </div>
          <p className="try-prereq">
            Linux or macOS with curl,{' '}
            <Link className="inline-link" href="/docs/get-started/quick-start#before-you-begin">
              Git
            </Link>
            , minisign, and OpenTofu.
          </p>
          <div className="try-links">
            <Link className="link-under" href="/docs/get-started/install">
              More install options <span aria-hidden="true">→</span>
            </Link>
            <Link
              className="link-under"
              href="/docs/get-started/quick-start#3-create-a-stack-and-add-its-repository"
              data-umami-event="quick-start-link"
              data-umami-event-place="try"
            >
              Continue the quick start
            </Link>
          </div>
        </div>
      </div>
    </section>
  );
}
