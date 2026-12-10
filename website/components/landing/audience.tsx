import Link from 'next/link';
import { compare } from '@/lib/landing';
import { Reveal } from './reveal';

export function Audience() {
  return (
    <section id="compare" className="sec" aria-labelledby="h-compare">
      <Reveal className="wrap">
        <div className="sec-head">
          <p className="sec-eyebrow">{compare.eyebrow}</p>
          <h2 id="h-compare">{compare.title}</h2>
          <p className="sec-sub">{compare.subhead}</p>
        </div>

        <div className="cmp-wrap">
          <table className="cmp-table">
            <caption className="sr-only">Comparison of running OpenTofu in plain CI versus Writ</caption>
            <thead>
              <tr>
                <th scope="col">Capability</th>
                <th scope="col">Plain CI (GitHub Actions / GitLab CI)</th>
                <th scope="col" className="cmp-col-writ">
                  Writ
                </th>
              </tr>
            </thead>
            <tbody>
              {compare.rows.map((row) => (
                <tr key={row.topic}>
                  <th scope="row" className="cmp-topic">
                    {row.topic}
                  </th>
                  <td data-label="Plain CI">
                    <div className="cmp-cell">
                      <span
                        className={row.ciMark === 'no' ? 'cmp-mark cmp-no' : 'cmp-mark cmp-partial'}
                        aria-label={row.ciMark === 'no' ? 'No' : 'Partial'}
                      >
                        {row.ciMark === 'no' ? '✕' : '~'}
                      </span>
                      <span>{row.ciText}</span>
                    </div>
                  </td>
                  <td className="cmp-cell-writ" data-label="Writ">
                    <div className="cmp-cell">
                      <span className="cmp-mark cmp-yes" aria-label="Yes">
                        ✓
                      </span>
                      <span>{row.writText}</span>
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>

        <div className="sec-foot-link">
          <Link className="sec-link" href={compare.linkHref}>
            {compare.linkText}
          </Link>
        </div>
      </Reveal>
    </section>
  );
}
