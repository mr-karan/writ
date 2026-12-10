'use client';

import { useEffect, useRef, useState } from 'react';
import { tagline } from '@/lib/landing';

const words = tagline.text.split(' ');

export function Tagline() {
  const sectionRef = useRef<HTMLElement>(null);
  // Default to all words lit so the section reads at full contrast without JS
  // and under prefers-reduced-motion.
  const [litCount, setLitCount] = useState(words.length);

  useEffect(() => {
    const el = sectionRef.current;
    if (!el) return;
    if (window.matchMedia('(prefers-reduced-motion: reduce)').matches) {
      setLitCount(words.length);
      return;
    }

    let raf = 0;
    const update = () => {
      raf = 0;
      const rect = el.getBoundingClientRect();
      const vh = window.innerHeight || 1;
      const start = vh * 0.85;
      const end = vh * 0.35;
      const progress = Math.min(1, Math.max(0, (start - rect.top) / (start - end)));
      setLitCount(Math.round(progress * words.length));
    };

    const onScroll = () => {
      if (!raf) raf = window.requestAnimationFrame(update);
    };

    update();
    window.addEventListener('scroll', onScroll, { passive: true });
    window.addEventListener('resize', onScroll, { passive: true });
    return () => {
      if (raf) window.cancelAnimationFrame(raf);
      window.removeEventListener('scroll', onScroll);
      window.removeEventListener('resize', onScroll);
    };
  }, []);

  return (
    <section ref={sectionRef} className="sec tagline-sec" aria-label="Core workflow">
      <div className="wrap tagline-wrap">
        <p className="tagline-copy">
          {words.map((word, idx) => (
            <span key={idx} className={idx < litCount ? 'tagline-word is-lit' : 'tagline-word'}>
              {word}
              {idx < words.length - 1 ? ' ' : ''}
            </span>
          ))}
        </p>
      </div>
    </section>
  );
}
