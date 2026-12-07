import Link from 'next/link';
import landing from '@/content/landing.json';
import { hero } from '@/lib/landing';
import { CopyButton } from './copy-button';
import { Voxel } from './voxel';

export function Hero() {
  const installCmd = landing.build.split('\n')[0];

  return (
    <section className="hero" aria-labelledby="h-hero">
      <Voxel name="shore" className="hero-flank hero-shore" />
      <Voxel name="keep" className="hero-flank hero-keep" />
      <div className="wrap hero-head">
        <h1 id="h-hero">{hero.title}</h1>
        <p className="hero-sub">{hero.subhead}</p>
        <div className="hero-actions">
          <Link className="btn btn-primary" href="/docs/get-started/quick-start">
            Quick start
          </Link>
          <div className="install-bar" aria-label="Install writ">
            <code className="install-cmd">
              <span className="install-prompt" aria-hidden="true">
                ${' '}
              </span>
              {installCmd}
            </code>
            <CopyButton text={installCmd} className="install-copy" />
          </div>
        </div>
      </div>
    </section>
  );
}
