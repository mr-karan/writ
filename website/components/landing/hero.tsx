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
            Review plans in CI without giving it cloud credentials. After you merge, sign in to apply the new plan from
            the default branch.
          </p>
          <p className="hero-bridge">
            You can keep your Terraform lock file and existing S3 state when switching to OpenTofu 1.13.9.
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
              <h2 className="try-heading">Start without a cloud account</h2>
              <CopyButton text={landing.setupCommands} className="copy-btn" event="copy-setup" />
            </div>
            <pre className="try-pre" tabIndex={0} role="group" aria-label="Install and start Writ locally">
              <code>{landing.setupCommands}</code>
            </pre>
          </div>
          <p className="try-prereq">
            On Linux or macOS, install curl,{' '}
            <Link className="inline-link" href="/docs/get-started/quick-start#before-you-begin">
              Git
            </Link>
            , minisign and OpenTofu 1.13.9. The example needs access to registry.opentofu.org.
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
