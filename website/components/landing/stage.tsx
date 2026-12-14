import Link from 'next/link';
import { stageTabs } from '@/lib/landing';
import { Shot } from './shot';

export function Stage() {
  return (
    <section id="ui" className="sec ui-band" aria-labelledby="h-stage">
      <div className="wrap">
        <div className="sec-head">
          <h2 id="h-stage">Review and apply changes in your browser</h2>
          <p>
            Open a plan to see what OpenTofu would replace or delete. If you have permission, choose{' '}
            <strong>Apply this plan</strong> to start the run.
          </p>
        </div>

        <fieldset className="ui-fieldset">
          <legend className="sr-only">Control UI views</legend>
          {stageTabs.map((tab, idx) => (
            <input
              key={tab.id}
              type="radio"
              name="ui-view"
              id={`ui-tab-${tab.id}`}
              className="tab-radio"
              defaultChecked={idx === 0}
            />
          ))}

          <div className="stage-bar">
            <div className="stage-seg">
              {stageTabs.map((tab) => (
                <label key={tab.id} htmlFor={`ui-tab-${tab.id}`} className={`stage-tab stage-tab-${tab.id}`}>
                  {tab.label}
                </label>
              ))}
            </div>
            <Link className="link-under" href="/docs/use/control-ui">
              Explore the control UI
            </Link>
          </div>

          <div className="stage-outer">
            <div className="stage-inner">
              {stageTabs.map((tab) => (
                <div key={tab.id} className={`stage-panel stage-panel-${tab.id}`}>
                  <h3 className="sr-only">{tab.label}</h3>
                  <Shot name={tab.shot} alt={tab.alt} />
                </div>
              ))}
            </div>
          </div>

          <div className="stage-meta">
            {stageTabs.map((tab) => (
              <div key={tab.id} className={`stage-caption-row stage-meta-${tab.id}`}>
                <p>{tab.caption}</p>
                <a className="link-under full-img-desktop-light" href={`/ui/${tab.shot}-1280-light.webp`}>
                  View full image <span className="sr-only">{tab.fullImageContext}</span>
                  <span aria-hidden="true">↗</span>
                </a>
                <a className="link-under full-img-desktop-dark" href={`/ui/${tab.shot}-1280-dark.webp`}>
                  View full image <span className="sr-only">{tab.fullImageContext}</span>
                  <span aria-hidden="true">↗</span>
                </a>
                <a className="link-under full-img-mobile-light" href={`/ui/${tab.shot}-390-light.webp`}>
                  View full image <span className="sr-only">{tab.fullImageContext}</span>
                  <span aria-hidden="true">↗</span>
                </a>
                <a className="link-under full-img-mobile-dark" href={`/ui/${tab.shot}-390-dark.webp`}>
                  View full image <span className="sr-only">{tab.fullImageContext}</span>
                  <span aria-hidden="true">↗</span>
                </a>
              </div>
            ))}
          </div>
        </fieldset>

        <ul className="built-in" aria-label="Built-in capabilities">
          <li>
            <svg aria-hidden="true" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.5">
              <path d="M3 10a7 7 0 0 1 12-5l2 2M17 3v4h-4M17 10A7 7 0 0 1 5 15l-2-2m0 4v-4h4" />
            </svg>
            <Link href="/docs/use/drift">Scheduled drift checks</Link>
          </li>
          <li>
            <svg aria-hidden="true" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.5">
              <path d="m10 2 6 3v5c0 4-6 8-6 8S4 14 4 10V5l6-3Z" />
              <path d="m7 10 2 2 4-4" />
            </svg>
            <Link href="/docs/policies/write-a-policy">OPA Rego policies</Link>
          </li>
          <li>
            <svg aria-hidden="true" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.5">
              <path d="M4 9V6a6 6 0 0 1 12 0v3" />
              <path d="M3 9h14v9H3Z" />
              <path d="M10 12v3" />
            </svg>
            <span>
              <Link href="/docs/use/migrate-state">Encrypted state in Writ</Link> or{' '}
              <Link href="/docs/server/aws-credentials#s3-backend-rules">existing S3 state</Link>
            </span>
          </li>
          <li>
            <svg aria-hidden="true" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.5">
              <path d="M6 2h8a2 2 0 0 1 2 2v12a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2Z" />
              <path d="M7 6h6M7 10h6M7 14h4" />
            </svg>
            <Link href="/docs/use/audit-log">Audit log</Link>
          </li>
        </ul>
      </div>
    </section>
  );
}
