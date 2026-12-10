import Link from 'next/link';
import { hero } from '@/lib/landing';
import { Shot } from './shot';

export function Hero() {
  return (
    <section className="hero" aria-labelledby="h-hero">
      <div className="wrap hero-head">
        <p className="hero-eyebrow">{hero.eyebrow}</p>
        <h1 id="h-hero" className="hero-title">
          {hero.titleLine1}
          <br />
          {hero.titleLine2}
        </h1>
        <p className="hero-sub">{hero.subhead}</p>
        <div className="hero-actions">
          <Link className="btn btn-primary" href={hero.primaryCta.href}>
            {hero.primaryCta.text}
          </Link>
          <Link className="link-quiet" href={hero.secondaryLink.href}>
            {hero.secondaryLink.text}
          </Link>
        </div>
      </div>

      <div className="wrap hero-stage">
        {hero.tabs.map((tab, idx) => (
          <input
            key={tab.id}
            type="radio"
            name="hero-ui-view"
            id={`ui-tab-${tab.id}`}
            className="stage-radio"
            defaultChecked={idx === 0}
          />
        ))}

        <div className="stage-tabs" role="tablist" aria-label="Control UI views">
          <div className="stage-seg">
            {hero.tabs.map((tab) => (
              <label key={tab.id} htmlFor={`ui-tab-${tab.id}`} className={`stage-tab stage-tab-${tab.id}`}>
                {tab.label}
              </label>
            ))}
          </div>
        </div>

        <div className="stage-outer">
          <div className="stage-inner">
            {hero.tabs.map((tab, idx) => (
              <div key={tab.id} className={`stage-panel stage-panel-${tab.id}`}>
                <Shot name={tab.shot} alt={tab.alt} eager={idx === 0} />
              </div>
            ))}
            <div className="stage-fade" aria-hidden="true" />
          </div>
        </div>
      </div>
    </section>
  );
}
