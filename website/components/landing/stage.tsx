import Link from 'next/link';
import { stageTabs } from '@/lib/landing';
import { Shot } from './shot';

/**
 * First-screen product stage embedded directly below the hero opening row.
 * Uses a pure-CSS radio fieldset so Plan, Overview, and Drift switch with
 * zero JavaScript and full keyboard accessibility.
 */
export function Stage() {
  return (
    <div id="ui" className="hero-stage">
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
          <div className="stage-headings">
            {stageTabs.map((tab) => (
              <h2 key={tab.id} className={`stage-heading stage-heading-${tab.id}`}>
                {tab.heading}
              </h2>
            ))}
          </div>
          <div className="stage-seg">
            {stageTabs.map((tab) => (
              <label key={tab.id} htmlFor={`ui-tab-${tab.id}`} className={`stage-tab stage-tab-${tab.id}`}>
                {tab.label}
              </label>
            ))}
          </div>
        </div>

        <div className="stage-outer">
          <div className="stage-inner">
            {stageTabs.map((tab, idx) => (
              <div key={tab.id} className={`stage-panel stage-panel-${tab.id}`}>
                <h3 className="sr-only">{tab.label}</h3>
                <Shot name={tab.shot} alt={tab.alt} eager={idx === 0} />
              </div>
            ))}
          </div>
        </div>

        <div className="stage-meta">
          {stageTabs.map((tab) => (
            <div key={tab.id} className={`stage-caption-row stage-meta-${tab.id}`}>
              <p>
                {tab.caption}
                {tab.id === 'drift' ? (
                  <>
                    {' '}
                    <Link className="inline-link" href="/docs/use/drift">
                      Scheduled drift checks
                    </Link>
                    .
                  </>
                ) : null}
              </p>
              <div className="stage-meta-links">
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
                <Link className="link-under" href="/docs/use/control-ui">
                  Explore the control UI
                </Link>
              </div>
            </div>
          ))}
        </div>
      </fieldset>
    </div>
  );
}
