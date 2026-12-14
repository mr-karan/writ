'use client';

import { FullSearchTrigger } from 'fumadocs-ui/layouts/shared/slots/search-trigger';
import Link from 'next/link';
import { usePathname } from 'next/navigation';
import { type ReactNode, useEffect, useRef, useState } from 'react';
import { useSiteVersion } from '@/components/provider';
import { Wordmark } from '@/components/wordmark';
import { primaryNavLinks } from '@/lib/layout.shared';
import { site } from '@/lib/site';

function normalizePath(p: string | null): string {
  if (!p || p === '/') return '/';
  return p.replace(/\/+$/, '');
}

export function SiteHeader({ docsTrigger }: { docsTrigger?: ReactNode }) {
  const pathname = normalizePath(usePathname());
  const version = useSiteVersion();
  const [hydrated, setHydrated] = useState(false);
  const detailsRef = useRef<HTMLDetailsElement>(null);
  const summaryRef = useRef<HTMLElement>(null);

  useEffect(() => {
    setHydrated(true);
  }, []);

  useEffect(() => {
    const details = detailsRef.current;
    if (!details) return;

    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && details.open) {
        details.open = false;
        summaryRef.current?.focus();
      }
    };
    const onPointerDown = (e: PointerEvent) => {
      if (details.open && e.target instanceof Node && !details.contains(e.target)) {
        details.open = false;
      }
    };
    window.addEventListener('keydown', onKeyDown);
    window.addEventListener('pointerdown', onPointerDown);
    return () => {
      window.removeEventListener('keydown', onKeyDown);
      window.removeEventListener('pointerdown', onPointerDown);
    };
  }, []);

  const closeMenu = () => {
    if (detailsRef.current) detailsRef.current.open = false;
  };

  const releaseUrl = `${site.repo}/releases/tag/${version}`;

  return (
    <header className="site-header">
      <div className="site-header-inner">
        <div className="site-header-left">
          {hydrated && docsTrigger ? <span className="site-guides-slot">{docsTrigger}</span> : null}
          <Link href="/" aria-label="Writ home" className="brand">
            <Wordmark />
          </Link>
        </div>

        <div className="site-header-search">
          {hydrated ? (
            <FullSearchTrigger className="site-search-trigger" />
          ) : (
            <Link href="/docs" className="site-search-fallback">
              All guides
            </Link>
          )}
        </div>

        <nav className="site-header-nav" aria-label="Primary">
          {primaryNavLinks.map((item) => {
            const isCurrent = item.exactPath !== undefined && pathname === item.exactPath;
            return (
              <Link
                key={item.href}
                href={item.href}
                className="site-nav-link"
                aria-current={isCurrent ? 'page' : undefined}
                data-umami-event={item.umamiEvent}
                data-umami-event-place={item.umamiPlace}
              >
                {item.label}
              </Link>
            );
          })}
          <a href={releaseUrl} className="ver-badge" aria-label={`Writ release ${version}`}>
            {version}
          </a>
          <a
            href={site.repo}
            className="site-nav-link"
            data-umami-event="github-link"
            data-umami-event-place="header"
          >
            GitHub
          </a>
        </nav>

        <details ref={detailsRef} className="site-menu">
          <summary ref={summaryRef} className="site-menu-btn">
            Menu
          </summary>
          <div className="site-menu-panel" role="region" aria-label="Navigation menu">
            {primaryNavLinks.map((item) => {
              const isCurrent = item.exactPath !== undefined && pathname === item.exactPath;
              return (
                <Link
                  key={item.href}
                  href={item.href}
                  className="site-menu-link"
                  aria-current={isCurrent ? 'page' : undefined}
                  data-umami-event={item.umamiEvent}
                  data-umami-event-place={item.umamiPlace}
                  onClick={closeMenu}
                >
                  {item.label}
                </Link>
              );
            })}
            <div className="site-menu-foot">
              <a href={releaseUrl} className="ver-badge" aria-label={`Writ release ${version}`} onClick={closeMenu}>
                {version}
              </a>
              <a
                href={site.repo}
                className="site-menu-ext"
                data-umami-event="github-link"
                data-umami-event-place="header"
                onClick={closeMenu}
              >
                GitHub
              </a>
            </div>
          </div>
        </details>
      </div>
    </header>
  );
}
