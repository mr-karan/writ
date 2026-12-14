import { DocsBody, DocsPage, DocsTitle } from 'fumadocs-ui/layouts/docs/page';
import type { Metadata } from 'next';
import { notFound } from 'next/navigation';
import { getMDXComponents } from '@/components/mdx';
import { pages, socialCardPath } from '@/content.manifest';
import { canonicalUrl, repoUrl, site } from '@/lib/site';
import { source } from '@/lib/source';

interface Props {
  params: Promise<{ slug?: string[] }>;
}

/** Legacy docs/README.md fragment aliases preserved on the /docs hub H2s. */
const hubAliases: Record<string, string> = {
  'start-here': 'get-started',
  'plan-and-apply-changes': 'use-writ',
  'set-up-ci': 'ci-and-automation',
  'understand-a-result': 'concepts',
  'set-up-a-team-server': 'run-a-server',
  'write-policies': 'policies',
  reference: 'cli',
};

/** The repository files a page was cut from, in the order they appear on it. */
function sourcesOf(slug: string[]): string[] {
  const key = slug.join('/');
  const page = pages.find((p) => p.slug === key || p.slug === (key === '' ? 'index' : `${key}/index`));
  const files = page?.parts.flatMap((part) => ('file' in part ? [part.file] : [])) ?? [];
  return [...new Set(files)];
}

export default async function Page({ params }: Props) {
  const { slug = [] } = await params;
  const page = source.getPage(slug);
  if (!page) notFound();

  const isHub = slug.length === 0;
  const MDX = page.data.body;
  const files = sourcesOf(slug);
  const raw = `/raw/${isHub ? 'index' : slug.join('/')}.md`;
  const pagePath = isHub ? '/docs' : `/docs/${slug.join('/')}`;
  const canonical = canonicalUrl(pagePath);

  const jsonLd = {
    '@context': 'https://schema.org',
    '@type': 'WebPage',
    name: page.data.title,
    description: page.data.description,
    url: canonical,
    isPartOf: {
      '@type': 'WebSite',
      name: site.name,
      url: site.url,
    },
  };

  return (
    <DocsPage toc={page.data.toc}>
      <script type="application/ld+json" dangerouslySetInnerHTML={{ __html: JSON.stringify(jsonLd) }} />
      <DocsTitle id="main-content" tabIndex={-1} className="docs-title outline-none">
        {page.data.title}
      </DocsTitle>
      <DocsBody className={isHub ? 'docs-hub' : undefined}>
        <MDX components={getMDXComponents(undefined, isHub ? { hubAliases } : undefined)} />
      </DocsBody>
      <footer className="docs-source-links">
        {files.length === 1 ? (
          <a href={repoUrl(files[0])}>Source on GitHub</a>
        ) : (
          files.map((file, i) => (
            <span key={file} className="docs-source-item">
              {i > 0 ? <span aria-hidden="true">·</span> : null}
              <a href={repoUrl(file)}>
                <code>{file}</code>
              </a>
            </span>
          ))
        )}
        <span aria-hidden="true">·</span>
        <a href={raw}>Plain Markdown</a>
      </footer>
    </DocsPage>
  );
}

export function generateStaticParams() {
  return source.generateParams();
}

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const { slug = [] } = await params;
  const page = source.getPage(slug);
  if (!page) notFound();

  const pagePath = slug.length === 0 ? '/docs' : `/docs/${slug.join('/')}`;
  const canonical = canonicalUrl(pagePath);
  const ogImage = socialCardPath(slug.length === 0 ? 'index' : slug.join('/'));
  const fullTitle = `${page.data.title} · ${site.name}`;

  return {
    title: page.data.title,
    description: page.data.description,
    alternates: { canonical },
    openGraph: {
      title: fullTitle,
      description: page.data.description,
      type: 'article',
      url: canonical,
      siteName: site.name,
      images: [{ url: ogImage, width: 1200, height: 630, alt: fullTitle }],
    },
    twitter: {
      card: 'summary_large_image',
      title: fullTitle,
      description: page.data.description,
      images: [ogImage],
    },
  };
}
