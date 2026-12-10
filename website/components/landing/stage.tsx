import { stage } from '@/lib/landing';
import { Reveal } from './reveal';
import { Shot } from './shot';

export function Stage() {
  return (
    <section id="ui" className="sec sec-stage" aria-labelledby="h-stage">
      <Reveal className="wrap">
        <div className="stage-head">
          <h2 id="h-stage">{stage.title}</h2>
        </div>

        <div className="ui-stage">
          {stage.tabs.map((tab, idx) => (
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
              {stage.tabs.map((tab) => (
                <label key={tab.id} htmlFor={`ui-tab-${tab.id}`} className={`stage-tab stage-tab-${tab.id}`}>
                  {tab.label}
                </label>
              ))}
            </div>
          </div>

          <div className="stage-outer">
            <div className="stage-inner">
              {stage.tabs.map((tab, idx) => (
                <div key={tab.id} className={`stage-panel stage-panel-${tab.id}`}>
                  <Shot name={tab.shot} alt={tab.alt} eager={idx === 0} />
                </div>
              ))}
              <div className="stage-fade" aria-hidden="true" />
            </div>
          </div>
        </div>
      </Reveal>
    </section>
  );
}
