import Link from 'next/link';
import { SiteHeader } from '@/components/site-header';

export default function NotFound() {
  return (
    <div className="landing flex flex-1 flex-col">
      <SiteHeader />
      <main id="main-content" tabIndex={-1} className="flex flex-1 flex-col outline-none">
        <div className="wrap flex flex-1 flex-col justify-center py-24">
          <h1 className="not-found-title">Page not found</h1>
          <p className="lede mt-6 max-w-[36rem]">Check the address or find the guide you need.</p>
          <div className="mt-8 flex flex-wrap gap-3">
            <Link href="/docs" className="btn btn-primary">
              Open the docs
            </Link>
            <Link href="/" className="btn btn-ghost">
              Go home
            </Link>
          </div>
        </div>
      </main>
    </div>
  );
}
