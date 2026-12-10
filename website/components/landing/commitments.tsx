import { commitments } from '@/lib/landing';
import { Reveal } from './reveal';

export function Commitments() {
  return (
    <section className="sec" aria-label="Architecture and license commitments">
      <Reveal className="wrap">
        <div className="grid-3 commit-grid">
          {commitments.map((item) => (
            <article key={item.title} className="commit-card">
              <p className="commit-eyebrow">{item.eyebrow}</p>
              <h3>{item.title}</h3>
              <p>{item.text}</p>
            </article>
          ))}
        </div>
      </Reveal>
    </section>
  );
}
