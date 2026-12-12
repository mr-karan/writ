import './global.css';
import type { Metadata, Viewport } from 'next';
import Script from 'next/script';
import type { ReactNode } from 'react';
import { Provider } from '@/components/provider';
import { site } from '@/lib/site';
import { mono, sans } from './fonts';

export const metadata: Metadata = {
  metadataBase: new URL('https://writ.mrkaran.dev'),
  title: { default: `${site.name}: ${site.tagline}`, template: `%s · ${site.name}` },
  description: site.description,
  openGraph: {
    title: `${site.name}: ${site.tagline}`,
    description: site.description,
    type: 'website',
    url: 'https://writ.mrkaran.dev',
    siteName: site.name,
    images: [{ url: '/og.png', width: 1200, height: 630, alt: 'Writ: take apply out of CI.' }],
  },
  twitter: {
    card: 'summary_large_image',
    title: `${site.name}: ${site.tagline}`,
    description: site.description,
    images: ['/og.png'],
  },
};

export const viewport: Viewport = {
  themeColor: [
    { media: '(prefers-color-scheme: light)', color: '#ffffff' },
    { media: '(prefers-color-scheme: dark)', color: '#000000' },
  ],
};

export default function RootLayout({ children }: { children: ReactNode }) {
  return (
    <html lang="en" className={`${sans.variable} ${mono.variable}`} suppressHydrationWarning>
      <body className="flex min-h-screen flex-col">
        <a href="#main-content" className="skip-link">
          Skip to content
        </a>
        <Provider>{children}</Provider>
        <Script
          src="https://um.mrkaran.dev/script.js"
          data-website-id="c1b3e404-0e4e-4b2a-b7cf-6bd8668aca9b"
          data-domains="writ.mrkaran.dev"
          strategy="afterInteractive"
          defer
        />
      </body>
    </html>
  );
}
