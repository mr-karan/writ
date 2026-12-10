import Link from 'next/link';
import landing from '@/content/landing.json';
import { hero } from '@/lib/landing';

function PlanLines({ text }: { text: string }) {
  return (
    <>
      {text.split('\n').map((line, i) => {
        if (line.startsWith('OpenTofu ') || line.startsWith('Plan: ') || line.startsWith('Apply: ')) {
          return (
            <span key={i} className="b-line b-hi">
              {line}
            </span>
          );
        }
        if (/^\s+\+ /.test(line)) {
          const idx = line.indexOf('+');
          return (
            <span key={i} className="b-line">
              {line.slice(0, idx)}
              <span className="b-add">+</span>
              {line.slice(idx + 1)}
            </span>
          );
        }
        return (
          <span key={i} className="b-line">
            {line || ' '}
          </span>
        );
      })}
    </>
  );
}

export function Hero() {
  return (
    <section className="hero" aria-labelledby="h-hero">
      <div className="wrap">
        <div className="hero-head">
          <h1 id="h-hero" className="hero-title">
            Take <span className="hero-cmd">apply</span> out of CI.
            <br />
            Run it on a server you own.
          </h1>
          <p className="hero-sub">
            <strong>{hero.subheadLead}</strong> {hero.subheadBody}
          </p>
          <div className="hero-actions">
            <Link className="btn btn-primary" href={hero.primaryCta.href}>
              {hero.primaryCta.text}
            </Link>
            <Link className="link-under" href={hero.secondaryLink.href}>
              {hero.secondaryLink.text}
            </Link>
          </div>
          <p className="hero-proof">
            {hero.proof[0]}
            <span aria-hidden="true">·</span>
            {hero.proof[1]}
          </p>
        </div>

        <figure className="boundary" aria-label="Trust boundary between CI planning and server-side apply">
          <div className="b-pane b-pane-out">
            <div className="b-head">
              <span className="b-who">
                {hero.boundary.leftWho}
                <span>{hero.boundary.leftAction}</span>
              </span>
              <span className="b-chip">{hero.boundary.leftChip}</span>
            </div>
            <pre className="b-pre">
              <code>
                <PlanLines text={landing.heroPlan} />
              </code>
            </pre>
          </div>

          <div className="b-pane b-pane-in">
            <div className="b-head">
              <span className="b-who">
                {hero.boundary.rightWho}
                <span>{hero.boundary.rightAction}</span>
              </span>
              <span className="b-chip b-chip-key">{hero.boundary.rightChip}</span>
            </div>
            <pre className="b-pre">
              <code>
                <PlanLines text={landing.heroApply} />
                <span className="b-line"> </span>
                <span className="b-line b-dim">{'STATUS   BY           PLAN'}</span>
                <span className="b-line">
                  {`${landing.heroRun.status}  `}
                  <span className="b-hi">{landing.heroRun.by}</span>
                  {`  ${landing.heroRun.plan}`}
                </span>
              </code>
            </pre>
          </div>
        </figure>
      </div>
    </section>
  );
}
