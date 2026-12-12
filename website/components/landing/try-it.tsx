import Link from 'next/link';
import { setupCommands } from '@/lib/landing';
import { CopyButton } from './copy-button';

export function TryIt() {
  return (
    <section id="try" className="sec wrap try" aria-labelledby="h-try">
      <div>
        <h2 id="h-try">
          Try it without
          <br />a cloud account
        </h2>
        <p>Start a local server, then plan the example stack.</p>
        <Link
          className="btn btn-primary"
          href="/docs/get-started/quick-start"
          data-umami-event="quick-start-link"
          data-umami-event-place="try"
        >
          Follow the quick start
        </Link>
      </div>

      <div>
        <div className="term">
          <div className="term-bar">
            <span>Install and start locally</span>
            <CopyButton text={setupCommands} event="copy-setup" />
          </div>
          <pre>
            <code>
              {setupCommands.split('\n').map((line) => (
                <span key={line} className="tl">
                  <span className="who">$ </span>
                  {line}
                </span>
              ))}
            </code>
          </pre>
        </div>
        <p className="try-note">
          Runs on Linux or macOS. Needs Git, minisign, and OpenTofu 1.13.9.{' '}
          <Link className="link-under" href="/docs/get-started/install">
            Install options
          </Link>
        </p>
      </div>
    </section>
  );
}
