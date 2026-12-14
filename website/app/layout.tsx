import './global.css';
import type { Metadata, Viewport } from 'next';
import Script from 'next/script';
import type { ReactNode } from 'react';
import { Provider } from '@/components/provider';
import landing from '@/content/landing.json';
import { canonicalUrl, site } from '@/lib/site';
import { mono, sans } from './fonts';

const homeTitle = `${site.name} · ${site.tagline}`;
const ogAlt = 'Writ self-hosted control plane for OpenTofu. CI sends a commit ID and a teammate starts the apply.';

export const metadata: Metadata = {
  metadataBase: new URL(site.url),
  title: { default: homeTitle, template: `%s · ${site.name}` },
  description: site.description,
  alternates: { canonical: canonicalUrl('/') },
  manifest: '/site.webmanifest',
  icons: {
    icon: [
      { url: '/icon.svg', type: 'image/svg+xml' },
      { url: '/favicon-64.png', sizes: '64x64', type: 'image/png' },
    ],
    apple: [{ url: '/apple-touch-icon.png', sizes: '180x180', type: 'image/png' }],
  },
  openGraph: {
    title: homeTitle,
    description: site.description,
    type: 'website',
    url: canonicalUrl('/'),
    siteName: site.name,
    images: [{ url: '/og.png', width: 1200, height: 630, alt: ogAlt }],
  },
  twitter: {
    card: 'summary_large_image',
    title: homeTitle,
    description: site.description,
    images: ['/og.png'],
  },
};

export const viewport: Viewport = {
  themeColor: [
    { media: '(prefers-color-scheme: light)', color: '#fbf9f4' },
    { media: '(prefers-color-scheme: dark)', color: '#191713' },
  ],
};

export default function RootLayout({ children }: { children: ReactNode }) {
  return (
    <html lang="en" className={`${sans.variable} ${mono.variable}`} suppressHydrationWarning>
      <body className="flex min-h-screen flex-col">
        <a href="#main-content" className="skip-link">
          Skip to content
        </a>
        <Provider version={landing.version}>{children}</Provider>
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
