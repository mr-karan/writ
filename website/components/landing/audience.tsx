import { audience } from '@/lib/landing';
import { Reveal } from './reveal';

export function Audience() {
  return (
    <section className="sec" aria-labelledby="h-audience">
      <Reveal className="wrap">
        <div className="sec-head">
          <h2 id="h-audience">{audience.title}</h2>
        </div>
        <div className="grid-2">
          {audience.items.map((item) => (
            <article key={item.title} className="surface-card">
              <span className="accent-dot" aria-hidden="true" />
              <h3>{item.title}</h3>
              <p>{item.text}</p>
            </article>
          ))}
        </div>
      </Reveal>
    </section>
  );
}
