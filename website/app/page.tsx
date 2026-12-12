import { Footer } from '@/components/landing/footer';
import { Header } from '@/components/landing/header';
import { Hero } from '@/components/landing/hero';
import { SelfHost } from '@/components/landing/self-host';
import { Stage } from '@/components/landing/stage';
import { TryIt } from '@/components/landing/try-it';

export default function Home() {
  return (
    <div className="landing">
      <Header />
      <main id="main-content">
        <Hero />
        <Stage />
        <SelfHost />
        <TryIt />
      </main>
      <Footer />
    </div>
  );
}
