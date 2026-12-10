import { workflow } from '@/lib/landing';
import { Reveal } from './reveal';

export function Workflow() {
  return (
    <section id="how" className="sec" aria-labelledby="h-how">
      <Reveal className="wrap">
        <div className="sec-head">
          <h2 id="h-how">{workflow.title}</h2>
        </div>

        <ol className="grid-3 step-list">
          {workflow.steps.map((step) => (
            <li key={step.num} className="surface-card">
              <span className="step-num">{step.num}</span>
              <h3>{step.title}</h3>
              <p>{step.text}</p>
            </li>
          ))}
        </ol>
      </Reveal>
    </section>
  );
}
