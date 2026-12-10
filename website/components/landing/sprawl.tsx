import Link from 'next/link';
import { sprawl } from '@/lib/landing';
import { Reveal } from './reveal';

export function Sprawl() {
  return (
    <section className="sec" aria-labelledby="h-sprawl">
      <Reveal className="wrap">
        <div className="sec-head">
          <p className="sec-eyebrow">{sprawl.eyebrow}</p>
          <h2 id="h-sprawl">{sprawl.title}</h2>
          <p className="sec-sub">{sprawl.subhead}</p>
        </div>

        <div className="sprawl-grid">
          <div className="sprawl-box sprawl-before">
            <div className="sprawl-head">
              <span className="sprawl-label">{sprawl.beforeLabel}</span>
            </div>
            <ul className="sprawl-tiles">
              {sprawl.beforeItems.map((item) => (
                <li key={item.name} className="sprawl-tile">
                  <span className="sprawl-tile-name">{item.name}</span>
                  <span className="sprawl-tile-note">{item.note}</span>
                </li>
              ))}
            </ul>
            <p className="sprawl-foot">{sprawl.beforeFoot}</p>
          </div>

          <div className="sprawl-arrow" aria-hidden="true">
            <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" strokeWidth="1.75" strokeLinecap="round" strokeLinejoin="round">
              <path d="M5 12h14" />
              <path d="m13 6 6 6-6 6" />
            </svg>
          </div>

          <div className="sprawl-box sprawl-after">
            <div className="sprawl-head">
              <span className="sprawl-label sprawl-label-brand">{sprawl.afterLabel}</span>
              <span className="sprawl-meta">{sprawl.afterMeta}</span>
            </div>
            <ul className="sprawl-pills">
              {sprawl.afterItems.map((item) => (
                <li key={item} className="sprawl-pill">
                  {item}
                </li>
              ))}
            </ul>
            <p className="sprawl-foot sprawl-foot-accent">{sprawl.afterFoot}</p>
          </div>
        </div>

        <div className="sec-foot-link">
          <Link className="sec-link" href={sprawl.linkHref}>
            {sprawl.linkText}
          </Link>
        </div>
      </Reveal>
    </section>
  );
}
