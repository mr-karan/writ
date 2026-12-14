import { Compare } from '@/components/landing/compare';
import { Faq } from '@/components/landing/faq';
import { Footer } from '@/components/landing/footer';
import { Hero } from '@/components/landing/hero';
import { Policy } from '@/components/landing/policy';
import { SelfHost } from '@/components/landing/self-host';
import { Workflow } from '@/components/landing/workflow';
import { SiteHeader } from '@/components/site-header';
import landing from '@/content/landing.json';
import { repoUrl, site } from '@/lib/site';

const jsonLd = {
  '@context': 'https://schema.org',
  '@type': 'SoftwareApplication',
  name: site.name,
  applicationCategory: 'DeveloperApplication',
  operatingSystem: 'Linux, macOS',
  softwareVersion: landing.version,
  license: repoUrl('LICENSE'),
  url: site.url,
  codeRepository: site.repo,
  description: site.description,
  offers: {
    '@type': 'Offer',
    price: '0',
    priceCurrency: 'USD',
  },
};

export default function Home() {
  return (
    <div className="landing">
      <script type="application/ld+json" dangerouslySetInnerHTML={{ __html: JSON.stringify(jsonLd) }} />
      <SiteHeader />
      <main id="main-content" tabIndex={-1} className="outline-none">
        <Hero />
        <Workflow />
        <Policy />
        <Compare />
        <Faq />
        <SelfHost />
      </main>
      <Footer />
    </div>
  );
}
