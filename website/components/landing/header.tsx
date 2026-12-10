'use client';

import Link from 'next/link';
import { useEffect, useState } from 'react';
import { HeaderControls } from '@/components/header-controls';
import { Wordmark } from '@/components/wordmark';
import { site } from '@/lib/site';

const navLinks = [
  { label: 'Features', href: '#features' },
  { label: 'How it works', href: '#how' },
  { label: 'Docs', href: '/docs' },
  { label: 'GitHub', href: site.repo, external: true },
] as const;

export function Header() {
  const [menuOpen, setMenuOpen] = useState(false);

  useEffect(() => {
    if (!menuOpen) return;
    const prev = document.body.style.overflow;
    document.body.style.overflow = 'hidden';
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setMenuOpen(false);
    };
    document.addEventListener('keydown', onKey);
    return () => {
      document.body.style.overflow = prev;
      document.removeEventListener('keydown', onKey);
    };
  }, [menuOpen]);

  return (
    <>
      <header className="nav-shell">
        <div className="nav-pill">
          <Link href="/" aria-label="Writ, home" className="brand" onClick={() => setMenuOpen(false)}>
            <Wordmark />
          </Link>

          <nav aria-label="Primary" className="nav-links">
            {navLinks.map((item) =>
              'external' in item ? (
                <a key={item.label} href={item.href}>
                  {item.label}
                </a>
              ) : (
                <Link key={item.label} href={item.href}>
                  {item.label}
                </Link>
              ),
            )}
          </nav>

          <div className="nav-right">
            <HeaderControls />
            <Link className="btn btn-primary btn-sm nav-cta" href="/docs/get-started/quick-start">
              Get started
            </Link>
            <button
              type="button"
              className="menu-toggle"
              aria-label={menuOpen ? 'Close navigation menu' : 'Open navigation menu'}
              aria-expanded={menuOpen}
              aria-controls="mobile-nav"
              onClick={() => setMenuOpen((v) => !v)}
            >
              <span className={menuOpen ? 'menu-bars is-open' : 'menu-bars'} aria-hidden="true">
                <span />
                <span />
              </span>
            </button>
          </div>
        </div>
      </header>

      <div id="mobile-nav" className={menuOpen ? 'mobile-drawer is-open' : 'mobile-drawer'} aria-hidden={!menuOpen}>
        <nav aria-label="Mobile" className="mobile-drawer-links">
          {navLinks.map((item, idx) =>
            'external' in item ? (
              <a
                key={item.label}
                href={item.href}
                style={{ transitionDelay: `${idx * 60}ms` }}
                onClick={() => setMenuOpen(false)}
              >
                {item.label}
              </a>
            ) : (
              <Link
                key={item.label}
                href={item.href}
                style={{ transitionDelay: `${idx * 60}ms` }}
                onClick={() => setMenuOpen(false)}
              >
                {item.label}
              </Link>
            ),
          )}
          <Link
            href="/docs/get-started/quick-start"
            className="btn btn-primary"
            style={{ transitionDelay: `${navLinks.length * 60}ms` }}
            onClick={() => setMenuOpen(false)}
          >
            Get started
          </Link>
        </nav>
      </div>
    </>
  );
}
