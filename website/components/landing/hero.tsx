import Link from 'next/link';
import landing from '@/content/landing.json';
import { CopyButton } from './copy-button';

export function Hero() {
  return (
    <section className="hero-sec wrap" aria-labelledby="h-hero">
      <div className="hero-grid">
        <div className="hero-copy">
          <h1 id="h-hero" className="hero-title">
            Run OpenTofu on your own server
          </h1>
          <p className="hero-sub">
            Review changes in GitHub or GitLab without giving CI cloud credentials. After you merge, Writ creates a new
            plan that only a signed-in teammate with permission can apply.
          </p>
          <div className="hero-actions">
            <Link
              className="btn btn-primary"
              href="/docs/get-started/quick-start"
              data-umami-event="quick-start-link"
              data-umami-event-place="hero"
            >
              Get started
            </Link>
            <a className="text-link" href="#workflow">
              See how it works
            </a>
          </div>
        </div>

        <figure className="hero-diagram" aria-label="How CI and teammates connect to your Writ server">
          <div className="arch-scene">
            <div className="arch-rail">
              <div className="arch-actor">
                <svg viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.5" aria-hidden="true">
                  <circle cx="6" cy="5" r="2" />
                  <circle cx="6" cy="15" r="2" />
                  <circle cx="14" cy="8" r="2" />
                  <path d="M6 7v6M14 10c0 2.5-2 3-8 3" />
                </svg>
                <span>CI</span>
              </div>

              <div className="arch-actor arch-actor-person">
                <svg viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.5" aria-hidden="true">
                  <circle cx="10" cy="6.5" r="3" />
                  <path d="M4.5 16.5c.8-3 2.8-4.5 5.5-4.5s4.7 1.5 5.5 4.5" strokeLinecap="round" />
                </svg>
                <span>Teammate</span>
              </div>
            </div>

            <div className="arch-connectors">
              <div className="arch-lane">
                <span className="arch-lane-label">Sends commit ID</span>
                <svg className="arch-line-h" viewBox="0 0 120 12" fill="none" preserveAspectRatio="none" aria-hidden="true">
                  <path d="M0 6h112" stroke="var(--color-control)" strokeWidth="1.5" />
                  <path d="M108 2l5 4-5 4" stroke="var(--color-control)" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" />
                </svg>
                <svg className="arch-line-v" viewBox="0 0 12 24" fill="none" aria-hidden="true">
                  <path d="M6 0v20" stroke="var(--color-control)" strokeWidth="1.5" />
                  <path d="M2 16l4 5 4-5" stroke="var(--color-control)" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" />
                </svg>
              </div>

              <div className="arch-lane arch-lane-apply">
                <span className="arch-lane-label">Starts apply</span>
                <svg className="arch-line-h" viewBox="0 0 120 12" fill="none" preserveAspectRatio="none" aria-hidden="true">
                  <path d="M0 6h112" stroke="var(--color-accent)" strokeWidth="1.5" />
                  <path d="M108 2l5 4-5 4" stroke="var(--color-accent)" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" />
                </svg>
                <svg className="arch-line-v" viewBox="0 0 12 24" fill="none" aria-hidden="true">
                  <path d="M6 0v20" stroke="var(--color-accent)" strokeWidth="1.5" />
                  <path d="M2 16l4 5 4-5" stroke="var(--color-accent)" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" />
                </svg>
              </div>
            </div>

            <div className="arch-server">
              <div className="arch-server-head">
                <svg viewBox="0 0 32 32" width="20" height="20" aria-hidden="true">
                  <rect width="32" height="32" rx="7" fill="var(--color-mark-ground)" />
                  <rect
                    x="0.75"
                    y="0.75"
                    width="30.5"
                    height="30.5"
                    rx="6.25"
                    fill="none"
                    stroke="var(--color-mark-ring)"
                    strokeWidth="1.5"
                  />
                  <path d="M7 10H10L13 16L16 10V16L13 22Z" fill="var(--color-mark-ink)" />
                  <path d="M16 10L19 16L22 10H25L19 22L16 16Z" fill="var(--color-mark)" />
                </svg>
                <span>Your Writ server</span>
              </div>
              <div className="arch-server-rows">
                <span>Runs OpenTofu</span>
                <span className="arch-server-creds">
                  <svg viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.5" aria-hidden="true">
                    <circle cx="7" cy="10" r="3.5" />
                    <path d="M10.5 10h7M15 10v2.5M17.5 10v2" strokeLinecap="round" />
                  </svg>
                  <span>Cloud credentials</span>
                </span>
              </div>
            </div>
          </div>
        </figure>

        <div id="try" className="hero-try">
          <div className="try-box">
            <div className="try-head">
              <h2 className="try-heading">Try Writ locally without a cloud account</h2>
              <CopyButton text={landing.setupCommands} className="copy-btn" event="copy-setup" />
            </div>
            <pre className="try-pre" tabIndex={0} role="group" aria-label="Install and start Writ locally">
              <code>{landing.setupCommands}</code>
            </pre>
          </div>
          <div className="try-meta">
            <p>
              Use Linux or macOS with curl,{' '}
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
      </div>
    </section>
  );
}
