import Link from 'next/link';
import { compareRows } from '@/lib/landing';

export function Compare() {
  return (
    <section id="compare" className="sec wrap" aria-labelledby="h-compare">
      <div className="sec-head-compact">
        <h2 id="h-compare">How Writ compares</h2>
        <p>
          If everyone who can merge already has cloud write access, plain CI is simpler and you probably don&apos;t need
          Writ. Writ is for teams that want cloud credentials off CI runners, per-run isolation on pull requests, and a
          human checkpoint before anything touches production.
        </p>
      </div>

      <div className="compare-scroll" tabIndex={0} role="region" aria-label="Comparison table">
        <table className="compare-table">
          <thead>
            <tr>
              <th scope="col">Capability</th>
              <th scope="col">Plain CI</th>
              <th scope="col">Atlantis</th>
              <th scope="col">Hosted control planes</th>
              <th scope="col" className="compare-writ-col">
                Writ
              </th>
            </tr>
          </thead>
          <tbody>
            {compareRows.map((row) => (
              <tr key={row.aspect}>
                <th scope="row">{row.aspect}</th>
                <td>{row.plainCi}</td>
                <td>{row.atlantis}</td>
                <td>{row.hosted}</td>
                <td className="compare-writ-col">{row.writ}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      <p className="compare-source">
        Third-party details come from each project&apos;s documentation as read on 2026-11-15 and 2026-11-16. See the
        full matrix in{' '}
        <Link className="inline-link" href="/docs/get-started/compare">
          Compare Writ
        </Link>
        .
      </p>
    </section>
  );
}
