import Link from 'next/link';
import { builtIn, stageTabs } from '@/lib/landing';
import { Shot } from './shot';

const icons: Record<(typeof builtIn)[number]['icon'], string[]> = {
  drift: ['M3 10a7 7 0 0 1 12-5l2 2M17 3v4h-4M17 10A7 7 0 0 1 5 15l-2-2m0 4v-4h4'],
  policy: ['m10 2 6 3v5c0 4-6 8-6 8S4 14 4 10V5l6-3Z', 'm7 10 2 2 4-4'],
  audit: ['M6 2h8a2 2 0 0 1 2 2v12a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2Z', 'M7 6h6M7 10h6M7 14h4'],
  state: ['M4 9V6a6 6 0 0 1 12 0v3', 'M3 9h14v9H3Z', 'M10 12v3'],
};

export function Stage() {
  return (
    <section id="ui" className="sec wrap" aria-labelledby="h-stage">
      <div className="split-head">
        <h2 id="h-stage">
          Review on GitHub or GitLab,
          <br />
          apply in Writ
        </h2>
        <p>
          After merge, Writ plans the default branch and checks Rego policy. A signed-in teammate with an apply grant
          applies that exact saved plan. Writ refuses it once the branch or the state moves, or a newer plan exists.
        </p>
      </div>

      <div className="ui-stage">
        {stageTabs.map((tab, idx) => (
          <input
            key={tab.id}
            type="radio"
            name="ui-view"
            id={`ui-tab-${tab.id}`}
            className="stage-radio"
            defaultChecked={idx === 0}
          />
        ))}

        <div className="stage-tabs" role="tablist" aria-label="Control UI views">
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
                <Shot name={tab.shot} alt={tab.alt} eager={idx === 0} />
              </div>
            ))}
            <div className="stage-fade" aria-hidden="true" />
          </div>
        </div>
      </div>

      <p className="stage-caption">
        <span>Real control UI captures. Secrets are masked.</span>
        <Link className="link-under" href="/docs/use/control-ui">
          Explore the control UI
        </Link>
      </p>

      <ul className="built-in" aria-label="Built in">
        {builtIn.map((item) => (
          <li key={item.icon}>
            <svg aria-hidden="true" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.3">
              {icons[item.icon].map((d) => (
                <path key={d} d={d} />
              ))}
            </svg>
            <Link href={item.href}>{item.text}</Link>
          </li>
        ))}
      </ul>
    </section>
  );
}
