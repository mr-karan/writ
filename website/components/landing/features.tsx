import Link from 'next/link';
import { features } from '@/lib/landing';

export function Features() {
  return (
    <section className="sec" aria-labelledby="h-features">
      <div className="wrap">
        <div className="sec-center">
          <h2 id="h-features">{features.title}</h2>
        </div>
        <ul className="features">
          {features.items.map((item) => (
            <li key={item.href}>
              <Link href={item.href}>
                <strong>{item.title}</strong>
                <span>{item.text}</span>
              </Link>
            </li>
          ))}
        </ul>
      </div>
    </section>
  );
}
